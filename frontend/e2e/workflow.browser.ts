import { test, expect, type Browser, type Page } from '@playwright/test'
import { readFile } from 'node:fs/promises'
import { resolve } from 'node:path'

test.describe.configure({ mode: 'serial' })

async function login(page: Page) {
  await page.goto('/')
  await page.getByRole('textbox', { name: '用户名', exact: true }).fill('browser_admin')
  await page.getByRole('textbox', { name: '密码', exact: true }).fill(process.env.NETSENTINEL_E2E_PASSWORD!)
  await page.getByRole('button', { name: '登录', exact: true }).click()
  await expect(page.getByRole('heading', { name: '工作台', exact: true })).toBeVisible()
}

test.beforeEach(async ({ page }) => { await login(page) })

test('补录、证据原文、认领备注与快照重跑保留历史', async ({ page }, info) => {
  await page.getByRole('link', { name: '数据集', exact: true }).click()
  await page.getByRole('button', { name: '补录授权日志', exact: true }).click()
  const dialog = page.getByRole('dialog', { name: '补录授权日志' })
  await dialog.getByRole('textbox', { name: '来源主机（必填）', exact: true }).fill('lab-gateway')
  await dialog.locator('input[type="file"]').setInputFiles(resolve('../Documentation/Testing/ManualBrowserTests/01-shift-ssh.log'))
  await dialog.getByRole('button', { name: '补录文件', exact: true }).click()
  await expect(dialog.getByRole('status')).toContainText('有效 9 行，异常 0 行，忽略 1 行')
  await dialog.getByRole('link', { name: '查看本次数据集', exact: true }).click()
  await page.getByRole('link', { name: '查看此输入的分析任务', exact: true }).click()
  await page.getByRole('link', { name: '查看详情', exact: true }).click()
  await expect(page.getByText('分析成功', { exact: true })).toBeVisible()
  const taskURL = page.url()
  await page.getByRole('link', { name: '查看本任务告警', exact: true }).click()
  await page.getByRole('row').filter({ hasText: 'R-001' }).getByRole('link', { name: '查看告警证据' }).click()
  const alertURL = page.url()
  await page.getByRole('link', { name: /查看原始第\s*9\s*行/ }).click()
  await expect(page.getByText(/sshd\[30512\]: Failed password for ops/)).toBeVisible()
  await page.getByRole('link', { name: '返回告警详情', exact: true }).click()
  await page.getByRole('button', { name: '认领此告警', exact: true }).click()
  await expect(page.getByText(/状态：已认领.*负责人：browser_admin/)).toBeVisible()
  await page.getByRole('textbox', { name: /备注内容/ }).fill('浏览器回归：已核对原始第9行')
  await page.getByRole('button', { name: '追加备注', exact: true }).click()
  await expect(page.getByText('追加备注已保存。', { exact: true })).toBeVisible()
  await page.goto(taskURL)
  await page.getByRole('button', { name: '重跑原快照', exact: true }).click()
  await expect(page).not.toHaveURL(taskURL)
  await expect(page.getByText('分析成功', { exact: true })).toBeVisible()
  await expect(page.getByText('新增告警', { exact: true }).locator('..')).toContainText('0')
  await expect(page.getByText('复用告警', { exact: true }).locator('..')).toContainText('2')
  await page.goto(alertURL)
  await expect(page.getByText('浏览器回归：已核对原始第9行', { exact: true })).toBeVisible()
  await expect(page.getByText(/状态：已认领.*负责人：browser_admin/)).toBeVisible()
  await page.screenshot({ path: info.outputPath('desktop.png'), animations: 'disabled' })
  await test.step('我的告警按当前账号查询，详情返回保留筛选和焦点', () => verifyMyAlerts(page))
})

async function verifyMyAlerts(page: Page) {
  const errors: string[] = []
  page.on('pageerror', error => errors.push(error.message))
  page.on('console', msg => { if (['error', 'warning'].includes(msg.type())) errors.push(msg.text()) })
  const screenshots = process.env.NETSENTINEL_E2E_SCREENSHOTS
  const account = await page.evaluate(() => sessionStorage.getItem('X-NetSentinel-Account'))
  const read = page.waitForRequest(request => new URL(request.url()).pathname === '/api/v1/alerts')
  await page.getByRole('link', { name: '我的', exact: true }).press('Enter')
  const request = new URL((await read).url()).searchParams
  expect(request.getAll('assignee_id')).toEqual([account])
  expect(request.get('view')).toBe('summary')
  await expect(page).toHaveURL('/me')
  await expect(page).toHaveTitle(/NetSentinel · 我的/)
  const region = page.getByRole('region', { name: '我负责的告警', exact: true })
  await expect(region.getByText('共 1 条')).toBeVisible()
  await expect(region.getByText(/R-003/)).toHaveCount(0)
  await region.getByRole('link', { name: '已关闭' }).press('Enter')
  await expect(region.getByText('没有符合当前条件的告警。')).toBeVisible()
  await region.getByRole('link', { name: '待跟进' }).press('Enter')
  await region.getByRole('button', { name: /筛选条件/ }).press('Enter')
  const filters = page.getByRole('dialog', { name: '筛选条件' })
  await expect(filters.getByText('负责人 ID')).toHaveCount(0)
  await filters.getByLabel('来源主机').fill('lab-gateway')
  await filters.getByRole('button', { name: '筛选告警' }).press('Enter')
  await expect(page).toHaveURL('/me?source_host=lab-gateway&status=acknowledged')
  const evidence = region.getByRole('link', { name: '查看告警证据' })
  await evidence.press('Enter')
  const history = page.getByRole('region', { name: '处置历史', exact: true })
  const entries = history.getByRole('listitem')
  await expect(entries).toHaveCount(2)
  await expect(entries.first()).toContainText('追加备注')
  await expect(entries.first()).not.toContainText('→')
  await expect(entries.last()).toContainText('待处置 → 已认领')
  await expect(entries.last()).toContainText('未认领 → browser_admin')
  if (screenshots) await history.screenshot({ path: resolve(screenshots, 'history-desktop.png') })
  await page.getByRole('link', { name: '返回我的告警' }).press('Enter')
  await expect(evidence).toBeFocused()
  await region.getByRole('button', { name: '移除筛选 来源主机 lab-gateway' }).click()
  await expect(page).toHaveURL('/me?status=acknowledged')
  await page.setViewportSize({ width: 375, height: 812 })
  await page.emulateMedia({ colorScheme: 'dark' })
  await expect(evidence).toBeVisible()
  await expect(page.locator('vite-error-overlay')).toHaveCount(0)
  if (screenshots) await page.screenshot({ path: resolve(screenshots, 'mine-mobile.png') })
  await evidence.click()
  const note = ['已核对来源主机与账号。', '第 9 行记录了第 5 次认证失败。', '第 10 行认证成功。', '待确认是否为本人操作。', '交接编号 ' + 'x'.repeat(180)].join('\n')
  await page.getByRole('textbox', { name: /备注内容/ }).fill(note)
  await page.getByRole('button', { name: '追加备注', exact: true }).click()
  await history.getByRole('button', { name: '展开全文' }).press('Enter')
  await expect(entries.first()).toContainText(note)
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true)
  await history.getByRole('button', { name: '收起', exact: true }).press('Enter')
  await history.evaluate(node => { node.scrollIntoView({ block: 'start' }); window.scrollBy(0, -72) })
  if (screenshots) await page.screenshot({ path: resolve(screenshots, 'history-mobile.png') })
  expect(errors).toEqual([])
  const endpoint = (url: URL) => url.pathname === '/api/v1/alerts'
  await page.route(endpoint, route => route.abort('failed'))
  await page.getByRole('link', { name: '返回我的告警' }).click()
  await expect(region.getByRole('alert')).toBeVisible()
  await page.unroute(endpoint)
  await region.getByRole('button', { name: '重新加载' }).press('Enter')
  await expect(evidence).toBeVisible()
}

test('从命中证据补查后续成功，保护人工备注、审计权限与失效会话', async ({ page, browser }) => {
  const errors: string[] = []
  page.on('pageerror', error => errors.push(error.message))
  page.on('console', msg => { if (['error', 'warning'].includes(msg.type())) errors.push(msg.text()) })
  await page.goto('/alerts')
  await page.getByRole('row').filter({ hasText: 'R-001' }).getByRole('link', { name: '查看告警证据' }).click()
  const section = page.getByRole('region', { name: 'Agent 调查', exact: true })
  await expect(page).toHaveURL(/\/alerts\//)
  await expect(page).toHaveTitle(/告警/)
  await expect(section.getByText('暂无调查记录。')).toBeVisible()
  await section.getByRole('button', { name: '开始调查' }).press('Enter')
  await expect(section.getByText('已核验', { exact: true }).last()).toBeVisible()
  const story = section.locator('.investigation-story')
  await expect(story).toContainText(/失败了 5 次.*11 秒后.*登录成功.*可能原因与影响.*建议处置.*账户持有人/)
  const timeline = section.getByText(/核验依据与时间线/)
  await expect(section.getByRole('region', { name: '调查时间线' })).toBeHidden()
  await timeline.press('Enter')
  await expect(section.getByRole('link', { name: /查看原始第 10 行/ })).toHaveAttribute('href', /view=lines&line=10$/)
  await expect(section.getByText(/补充事件/)).toHaveCount(1)
  await page.reload()
  const fill = section.getByRole('button', { name: '填入备注' })
  await expect(fill).toBeVisible()
  await expect(page.locator('vite-error-overlay')).toHaveCount(0)
  await section.evaluate(node => node.scrollIntoView({ block: 'start' }))
  const screenshots = process.env.NETSENTINEL_E2E_SCREENSHOTS
  await page.evaluate(() => window.scrollBy(0, -72))
  if (screenshots) await page.screenshot({ path: resolve(screenshots, 'agent-desktop.png') })
  const input = page.getByRole('textbox', { name: /备注内容/ })
  await input.fill('已有人工作业')
  await fill.click()
  await expect(input).toHaveValue('已有人工作业')
  await input.fill('')
  await fill.press('Enter')
  await expect(input).toBeFocused()
  await expect(input).toHaveValue(/失败了 5 次.*11 秒后.*登录成功.*账户持有人.*未经授权/)
  await expect(page.getByText('追加备注已保存。')).toHaveCount(0)
  await input.fill('')
  await page.setViewportSize({ width: 375, height: 812 })
  await page.getByRole('button', { name: '切换到深色模式', exact: true }).click()
  await section.scrollIntoViewIfNeeded()
  await expect(story).toBeVisible()
  await section.getByLabel(/调查历史/).click()
  await expect(page.locator('.ant-select-dropdown:visible').getByText('已核验', { exact: true })).toBeVisible()
  await page.keyboard.press('Escape')
  await timeline.press('Space')
  await expect(section.getByRole('link', { name: /查看原始第 10 行/ })).toBeVisible()
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true)
  await timeline.press('Enter')
  await section.locator('.investigation-result').evaluate(node => { node.scrollIntoView({ block: 'start' }); window.scrollBy(0, -68) })
  if (screenshots) await page.screenshot({ path: resolve(screenshots, 'agent-mobile.png') })
  expect(errors).toEqual([])
  const endpoint = '**/api/v1/investigations/*'
  await page.route(endpoint, route => route.abort('failed'))
  await section.getByRole('button', { name: '刷新调查' }).click()
  await expect(section.getByText(/上次成功读取/)).toBeVisible()
  await page.unroute(endpoint)
  await section.getByRole('button', { name: '刷新调查' }).click()
  await expect(section.getByText(/上次成功读取/)).toHaveCount(0)
  await verifyAuditor(page, browser)
  await test.step('无效引用不能形成结论，保留已查时间线与重试入口', async () => {
    await page.setViewportSize({ width: 1440, height: 960 })
    await page.getByRole('button', { name: '切换到浅色模式', exact: true }).click()
    await section.getByLabel('调查目标').click()
    await page.getByText('解释本次命中', { exact: true }).click()
    await section.getByRole('button', { name: '开始调查' }).click()
    await expect(section.getByText('部分结果', { exact: true })).toBeVisible()
    await expect(story).toContainText(/调查已达请求次数上限.*下一步核查/)
    await expect(story).not.toContainText(/可能原因与影响|建议处置/)
    await timeline.press('Enter')
    await expect(section.getByRole('link', { name: /查看原始第 9 行/ })).toBeVisible()
    await expect(section.getByText(/E_foreign|可能解释|调查预算耗尽/)).toHaveCount(0)
    await expect(section.getByRole('button', { name: '重试调查' })).toBeEnabled()
    await expect(input).toHaveValue('')
    await section.evaluate(node => { node.scrollIntoView({ block: 'start' }); window.scrollBy(0, -72) })
    if (screenshots) await page.screenshot({ path: resolve(screenshots, 'agent-partial.png') })
    await section.getByLabel(/调查历史/).click()
    await page.locator('.ant-select-dropdown:visible').getByText('已核验', { exact: true }).click()
    await expect(story).toContainText(/11 秒后.*登录成功/)
    await expect(section.getByRole('region', { name: '调查时间线' })).toBeHidden()
  })
  await page.context().clearCookies()
  await section.getByRole('button', { name: '刷新调查' }).click()
  await expect(page.getByRole('button', { name: '登录', exact: true })).toBeVisible()
  await expect(section).toHaveCount(0)
})

async function verifyWorkspaceAgent(page: Page) {
  const errors: string[] = []
  page.on('pageerror', error => errors.push(error.message))
  page.on('console', msg => { if (['error', 'warning'].includes(msg.type())) errors.push(msg.text()) })
  const screenshots = process.env.NETSENTINEL_E2E_SCREENSHOTS
  const trigger = page.getByRole('button', { name: '打开工作台助手' })
  const panel = page.getByRole('dialog', { name: '工作台助手' })
  const input = panel.getByRole('textbox')
  await page.goto('/')
  await expect(trigger).toBeVisible()
  await expect(page).toHaveURL('/')
  await expect(page).toHaveTitle(/工作台/)
  if (screenshots) await page.screenshot({ path: resolve(screenshots, 'chat-trigger.png') })
  // 即使已配置模型服务，助手标题也不展示供应商标识。
  await page.route('**/api/v1/agent', async route => {
    const response = await route.fetch()
    const json = await response.json()
    json.data.provider = 'DeepSeek'
    await route.fulfill({ response, json })
  }, { times: 1 })
  await trigger.press('Enter')
  await expect(input).toBeFocused()
  await expect(panel.getByRole('button', { name: '告警研判' })).toBeVisible()
  await expect(panel.getByText('排查待处置告警')).toBeVisible()
  await expect(panel.locator('header')).toHaveText('工作台助手')
  if (screenshots) await page.screenshot({ path: resolve(screenshots, 'chat-skills.png') })
  const example = '有哪些高危告警需要跟进？'
  await panel.getByRole('button', { name: example }).press('Enter')
  await expect(input).toBeFocused()
  await expect(input).toHaveValue(example)
  await input.press('End')
  await input.press('Shift+Enter')
  await expect(input).toHaveValue(example + '\n')
  await input.dispatchEvent('keydown', { key: 'Enter', isComposing: true })
  await expect(input).toHaveValue(example + '\n')
  await expect(panel.getByText(/Enter 发送/)).toHaveCount(0)
  const expand = panel.getByRole('button', { name: '展开对话' })
  const archive = panel.getByRole('complementary', { name: '历史对话' })
  const width = await panel.evaluate(node => node.clientWidth)
  await expand.press('Enter')
  await expect(archive).toBeVisible()
  await expect(input).toBeFocused()
  expect(await panel.evaluate(node => node.clientWidth)).toBeGreaterThan(2 * width)
  await expect(input).toHaveValue(example + '\n')
  await page.keyboard.press('Escape')
  await expect(expand).toBeVisible()
  await expect(archive).toBeHidden()
  await input.press('Escape')
  await trigger.press('Enter')
  await expect(input).toHaveValue(example + '\n')
  await expect(panel.getByRole('button', { name: '发送消息' })).toBeEnabled()
  await input.fill('有哪些高危告警？')
  await input.press('Enter')
  await expect(panel.getByText(/查到 1 条高危告警/)).toBeVisible()
  await expand.click()
  await expect(archive.getByText('有哪些高危告警？', { exact: true })).toBeVisible()
  await input.fill('只属于第一段的草稿')
  await panel.getByRole('button', { name: '新对话' }).click()
  await expect(input).toHaveValue('')
  await panel.getByRole('button', { name: '值班概览' }).click()
  await expect(panel.getByText(/条待处置。共/)).toBeVisible()
  await expect(archive.getByText('值班概览', { exact: true })).toBeVisible()
  await archive.getByRole('button', { name: /^有哪些高危告警/ }).click()
  await expect(input).toHaveValue('只属于第一段的草稿')
  await expect(panel.getByText(/查到 1 条高危告警/)).toBeVisible()
  const remove = archive.getByRole('button', { name: '删除对话 值班概览' })
  const dialog = page.getByRole('dialog', { name: '删除对话？', exact: true })
  const cancel = dialog.getByRole('button', { name: '取消' })
  const confirmDelete = dialog.getByRole('button', { name: '确认删除' })
  async function openDelete() {
    await remove.click()
    await expect(cancel).toBeFocused()
    await expect(dialog).toHaveCSS('opacity', '1')
    await expect(confirmDelete).toBeInViewport()
    // 遮罩需同时覆盖工作台顶栏，悬浮窗内打开时也不能穿透到背景。
    expect(await panel.evaluate(node => node.contains(document.elementFromPoint(16, 16)))).toBe(true)
  }
  const beforeDelete = await remove.boundingBox()
  await openDelete()
  await expect(dialog).toContainText('值班概览')
  await expect(dialog).toContainText('无法恢复')
  expect(await remove.boundingBox()).toEqual(beforeDelete)
  if (screenshots) await page.screenshot({ path: resolve(screenshots, 'chat-delete-expanded.png') })
  await page.keyboard.press('Tab')
  await expect(confirmDelete).toBeFocused()
  await page.keyboard.press('Escape')
  await expect(dialog).toBeHidden()
  await expect(remove).toBeFocused()
  await expect(input).toHaveValue('只属于第一段的草稿')
  await input.fill('')
  if (screenshots) await page.screenshot({ path: resolve(screenshots, 'chat-expanded.png') })
  await panel.getByRole('button', { name: '还原对话' }).click()
  await panel.getByRole('button', { name: '历史对话' }).click()
  await page.emulateMedia({ reducedMotion: 'no-preference' })
  await openDelete()
  if (screenshots) await page.screenshot({ path: resolve(screenshots, 'chat-delete-compact.png') })
  await cancel.click()
  await expect(remove).toBeFocused()
  await page.emulateMedia({ reducedMotion: 'reduce' })
  await panel.getByRole('button', { name: '返回对话' }).click()
  await panel.getByRole('link', { name: /R-003/ }).click()
  await expect(page).toHaveURL(/\/alerts\//)
  await expect(trigger).toBeVisible()
  // 模拟切页后权限和技能迟于历史记录返回，避免输入框提前接受追问。
  let release!: () => void
  const ready = new Promise<void>(resolve => { release = resolve })
  await page.route('**/api/v1/agent', async route => {
    await ready
    await route.continue()
  }, { times: 1 })
  await trigger.click()
  try {
    await expect(panel.getByText(/查到 1 条高危告警/)).toBeVisible()
    await expect(input).toHaveAttribute('placeholder', '正在读取可用技能…')
    await expect(input).not.toBeEditable()
  } finally {
    release()
  }
  await expect(input).toBeEditable()
  await input.fill('帮我认领这条')
  await input.press('Enter')
  const confirm = panel.getByRole('button', { name: '确认认领告警' })
  await expect(confirm).toBeVisible()
  await expect(page.getByRole('button', { name: '认领此告警' })).toBeVisible()
  await panel.getByRole('button', { name: '取消', exact: true }).click()
  await expect(panel.getByText('已取消，未提交操作。')).toBeVisible()
  await input.fill('现在认领这条')
  await input.press('Enter')
  await expect(confirm).toBeVisible()
  if (screenshots) await page.screenshot({ path: resolve(screenshots, 'chat-confirm.png') })
  await expect(page.locator('vite-error-overlay')).toHaveCount(0)
  expect(errors).toEqual([])
  // 首次确认已提交，但故意中断回执。重复确认必须取回原记录。
  let firstKey = ''
  const claim = '**/api/v1/alerts/*/claim'
  await page.route(claim, async route => {
    firstKey = route.request().headers()['idempotency-key']
    expect((await route.fetch()).status()).toBe(200)
    await route.abort('failed')
  }, { times: 1 })
  await confirm.click()
  await expect(panel.getByRole('button', { name: '停止重试' })).toBeVisible()
  await expect(panel.getByText(/认领告警已完成/)).toHaveCount(0)
  const replay = page.waitForResponse(claim)
  await confirm.click()
  expect((await replay).request().headers()['idempotency-key']).toBe(firstKey)
  await expect(panel.getByText(/认领告警已完成/)).toBeVisible()
  await expect(page.getByText(/状态：已认领.*负责人：browser_admin/)).toBeVisible()
  await input.press('Escape')
  await expect(trigger).toBeFocused()
  await page.reload()
  await trigger.click()
  await expect(panel.getByText(/本轮曾生成操作预览/)).toHaveCount(2)
  await expect(confirm).toHaveCount(0)
  await panel.getByRole('button', { name: '查看处置历史' }).click()
  await expect(panel.getByText(/待处置 → 已认领/)).toBeVisible()
  // 同一账号的另一个标签页先追加一轮。旧版本不能覆盖新回复，重读后保留未发送内容。
  const other = await page.context().newPage()
  try {
    await other.goto('/')
    await other.getByRole('button', { name: '打开工作台助手' }).click()
    const otherPanel = other.getByRole('dialog', { name: '工作台助手' })
    await expect(otherPanel.getByText(/待处置 → 已认领/)).toBeVisible()
    await otherPanel.getByRole('button', { name: '分析复核' }).click()
    await expect(otherPanel.getByText(/本页有 .* 个分析任务/)).toBeVisible()
  } finally { await other.close() }
  await input.fill('我的告警')
  await input.press('Enter')
  await expect(panel.getByRole('alert')).toContainText('对话已更新')
  await panel.getByRole('button', { name: '重新打开' }).click()
  await expect(panel.getByText(/本页有 .* 个分析任务/)).toBeVisible()
  await expect(input).toHaveValue('我的告警')
  await input.press('Enter')
  await expect(panel.getByText(/符合条件的告警共/)).toBeVisible()
  await expand.click()
  if (screenshots) await page.screenshot({ path: resolve(screenshots, 'chat-expanded-history.png') })
  await panel.getByRole('button', { name: '还原对话' }).click()
  await input.press('Escape')
  await page.setViewportSize({ width: 375, height: 812 })
  await page.getByRole('button', { name: '切换到深色模式' }).click()
  await trigger.click()
  await panel.getByRole('button', { name: '历史对话' }).click()
  await expect(archive.getByText('值班概览', { exact: true })).toBeVisible()
  if (screenshots) await page.screenshot({ path: resolve(screenshots, 'chat-history.png') })
  await openDelete()
  if (screenshots) await page.screenshot({ path: resolve(screenshots, 'chat-delete-mobile.png') })
  await cancel.press('Escape')
  await expect(remove).toBeFocused()
  await openDelete()
  const detailURL = (url: URL) => url.pathname.startsWith('/api/v1/agent/conversations/')
  let failDelete!: () => void
  const disconnected = new Promise<void>(resolve => { failDelete = resolve })
  await page.route(detailURL, async route => {
    if (route.request().method() !== 'DELETE') return route.continue()
    await disconnected
    await route.abort('failed')
  })
  try {
    await confirmDelete.click()
    await expect(confirmDelete).toBeDisabled()
    await expect(cancel).toBeDisabled()
    await expect(dialog.getByText(/中的所有消息将无法恢复/)).toBeFocused()
    await page.keyboard.press('Escape')
    await expect(dialog).toBeVisible()
  } finally { failDelete() }
  await expect(dialog.getByRole('alert')).toContainText('无法连接服务')
  if (screenshots) await page.screenshot({ path: resolve(screenshots, 'chat-delete-failed.png') })
  await page.unroute(detailURL)
  await confirmDelete.click()
  await expect(dialog).toBeHidden()
  await expect(archive.getByRole('heading', { name: '历史对话' })).toBeFocused()
  await expect(archive.getByText('值班概览', { exact: true })).toHaveCount(0)
  await panel.getByRole('button', { name: '新对话' }).click()
  await expect(panel.getByText(/认领告警已完成/)).toHaveCount(0)
  await expect(panel.getByText('核对当前告警')).toBeVisible()
  if (screenshots) await page.screenshot({ path: resolve(screenshots, 'chat-mobile-skills.png') })
  await page.route('**/api/v1/agent/chat', route => route.abort('failed'))
  await panel.getByRole('button', { name: '告警研判' }).click()
  await expect(panel.getByRole('alert')).toContainText('未收到查询结果')
  if (screenshots) await page.screenshot({ path: resolve(screenshots, 'chat-mobile-failure.png') })
  await page.unroute('**/api/v1/agent/chat')
  await panel.getByRole('button', { name: '重试' }).press('Enter')
  await expect(panel.getByRole('link', { name: /R-003.*本人负责/ })).toBeVisible()
  expect(await panel.evaluate(node => node.scrollWidth <= node.clientWidth && node.getBoundingClientRect().bottom <= innerHeight)).toBe(true)
  if (screenshots) await page.screenshot({ path: resolve(screenshots, 'chat-mobile.png') })
  await panel.getByRole('button', { name: '历史对话' }).click()
  // 断网期间手动重试仍应提示失败，随后恢复网络并等待 useAPI 自动补读。
  await page.route(detailURL, route => route.abort('failed'))
  await archive.getByRole('button', { name: /^有哪些高危告警/ }).click()
  await expect(panel.getByRole('alert')).toContainText('无法连接服务')
  const failedRead = page.waitForEvent('requestfailed', request => detailURL(new URL(request.url())))
  await panel.getByRole('button', { name: '重试', exact: true }).click()
  await failedRead
  await expect(panel.getByRole('alert')).toContainText('无法连接服务')
  await page.unroute(detailURL)
  await expect(panel.getByText(/待处置 → 已认领/)).toBeVisible()
  await expect(confirm).toHaveCount(0)
  await page.context().clearCookies()
  await panel.getByRole('button', { name: '值班概览' }).click()
  await expect(page.getByRole('button', { name: '登录', exact: true })).toBeVisible()
  await expect(panel).toHaveCount(0)
  await expect(trigger).toHaveCount(0)
}

test('告警与悬浮助手请求失败后可恢复，跨页追问并确认认领', async ({ page }) => {
  await page.getByRole('link', { name: '告警', exact: true }).click()
  await expect(page.getByText('符合条件的告警共 2 条', { exact: true })).toBeVisible()
  const alertsURL = (url: URL) => url.pathname === '/api/v1/alerts'
  await page.route(alertsURL, route => route.abort('failed'))
  await page.getByRole('button', { name: '刷新告警', exact: true }).click()
  await expect(page.getByText(/当前显示上次成功读取的数据/)).toBeVisible()
  await expect(page.getByRole('row').filter({ hasText: 'R-001' })).toBeVisible()
  await page.unroute(alertsURL)
  await page.getByRole('button', { name: '刷新告警', exact: true }).click()
  await expect(page.getByText(/当前显示上次成功读取的数据/)).toBeHidden()
  await expect(page.getByText('符合条件的告警共 2 条', { exact: true })).toBeVisible()
  await test.step('悬浮助手跨页追问，取消、确认认领和移动端故障恢复', () => verifyWorkspaceAgent(page))
})

test('375px、键盘菜单和深色模式可用，页面不整体横向溢出', async ({ page }, info) => {
  await page.setViewportSize({ width: 375, height: 812 })
  const menu = page.getByRole('button', { name: '打开菜单', exact: true })
  await menu.press('Enter')
  const close = page.getByRole('button', { name: '关闭', exact: true })
  await expect(close).toBeVisible()
  await close.press('Escape')
  await expect(close).toBeHidden()
  await expect(menu).toBeFocused()
  await page.getByRole('link', { name: '查看全部', exact: true }).click()
  await expect(page.getByRole('link', { name: '查看告警证据' })).toHaveCount(2)
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true)
  await page.getByRole('button', { name: '切换到深色模式', exact: true }).click()
  await expect(page.getByRole('button', { name: '切换到浅色模式', exact: true })).toBeVisible()
  await page.screenshot({ path: info.outputPath('mobile-dark.png'), animations: 'disabled' })
})

test('未配置授权时可登记待授权主机，不虚构连接或采集成功', async ({ page }) => {
  await page.getByRole('link', { name: '源主机', exact: true }).click()
  await page.getByRole('button', { name: '添加主机', exact: true }).click()
  const dialog = page.getByRole('dialog', { name: '添加主机', exact: true })
  await dialog.getByText('稍后配置', { exact: true }).click()
  await dialog.getByRole('textbox', { name: '来源主机名', exact: true }).fill('browser-pending')
  await dialog.getByRole('button', { name: '保存主机', exact: true }).click()
  await expect(page.getByRole('heading', { name: 'browser-pending', exact: true })).toBeVisible()
  await expect(page.getByText('待授权', { exact: true })).toBeVisible()
  await expect(page.getByRole('button', { name: '测试连接与预览', exact: true })).toBeDisabled()
  await page.getByRole('button', { name: '打开工作台助手' }).click()
  const panel = page.getByRole('dialog', { name: '工作台助手' })
  await panel.getByRole('button', { name: '采集巡检' }).click()
  await expect(panel.getByText(/当前状态为待授权/)).toBeVisible()
  await panel.getByRole('button', { name: '测试当前连接' }).click()
  await expect(panel.getByRole('alert')).toContainText('请先配置连接或绑定授权条目')
  await expect(panel.getByRole('button', { name: '确认测试连接' })).toHaveCount(0)
})

test('告警处置 409 后一次成功刷新恢复提交，读取失败时仍可重试', async ({ page }) => {
  // 延迟共享变更通知，模拟原页面尚未观察到其他会话的修改。
  // 详情、处置和恢复请求均使用真实隔离服务。
  await page.route('**/api/v1/changes*', () => {})
  await page.goto('/alerts')
  await page.getByRole('row').filter({ hasText: 'R-001' }).getByRole('link', { name: '查看告警证据' }).click()
  await expect(page.getByText(/状态：已认领.*负责人：browser_admin/)).toBeVisible()
  const id = new URL(page.url()).pathname.split('/').at(-1)!
  const detailPath = '/api/v1/alerts/' + id
  const actionsPath = detailPath + '/actions'
  const account = await page.evaluate(() => sessionStorage.getItem('X-NetSentinel-Account'))
  const headers = { Origin: new URL(page.url()).origin, 'X-NetSentinel-Account': account! }
  const session = await page.request.get('/api/v1/auth/me', { headers })
  expect(session.ok()).toBe(true)
  const csrf = (await session.json()).data.csrf_token as string

  async function concurrentNote(reason: string) {
    const detail = await page.request.get(detailPath, { headers })
    expect(detail.ok()).toBe(true)
    const version = (await detail.json()).data.row_version as number
    const result = await page.request.post(actionsPath, {
      headers: { ...headers, 'X-CSRF-Token': csrf, 'Idempotency-Key': 'concurrent-' + reason },
      data: { action: 'comment', reason, row_version: version },
    })
    expect(result.status()).toBe(200)
  }

  const input = page.getByRole('textbox', { name: /备注内容/ })
  const submit = page.getByRole('button', { name: '追加备注', exact: true })
  const refresh = page.getByRole('button', { name: '刷新状态并保留输入', exact: true })
  let rejectedKey = ''
  let rejectedVersion = 0
  async function conflict(local: string, external: string) {
    await input.fill(local)
    await concurrentNote(external)
    const rejected = page.waitForResponse(response => new URL(response.url()).pathname === actionsPath &&
      response.request().method() === 'POST')
    await submit.click()
    const response = await rejected
    expect(response.status()).toBe(409)
    rejectedKey = response.request().headers()['idempotency-key']
    rejectedVersion = response.request().postDataJSON().row_version
    await expect(submit).toBeDisabled()
    await expect(input).toHaveValue(local)
  }

  async function save(local: string) {
    const accepted = page.waitForResponse(response => new URL(response.url()).pathname === actionsPath &&
      response.request().method() === 'POST')
    await submit.click()
    const response = await accepted
    expect(response.status()).toBe(200)
    expect(response.request().headers()['idempotency-key']).not.toBe(rejectedKey)
    expect(response.request().postDataJSON().row_version).toBeGreaterThan(rejectedVersion)
    await expect(page.getByText('追加备注已保存。', { exact: true })).toBeVisible()
    await expect(page.getByText(local, { exact: true })).toBeVisible()
    await expect(input).toHaveValue('')
  }

  await conflict('conflict-local-first', 'conflict-external-first')
  await refresh.click()
  await expect(submit).toBeEnabled()
  await expect(input).toHaveValue('conflict-local-first')
  await expect(page.getByText('处置记录已变化，输入已保留。请核对负责人和状态后点击刷新。', { exact: true })).toBeHidden()
  await save('conflict-local-first')

  await conflict('conflict-local-retry', 'conflict-external-retry')
  const detailURL = (url: URL) => url.pathname === detailPath
  await page.route(detailURL, route => route.abort('failed'))
  await refresh.click()
  await expect(page.getByText(/当前显示上次成功读取的数据/)).toBeVisible()
  await expect(submit).toBeDisabled()
  await expect(input).toHaveValue('conflict-local-retry')
  await expect(refresh).toBeEnabled()
  await page.unroute(detailURL)
  await refresh.press('Enter')
  await expect(submit).toBeEnabled()
  await expect(input).toHaveValue('conflict-local-retry')
  await save('conflict-local-retry')

  // 服务端已写入、客户端未收到响应时，读取新版本后仍沿用原意图的幂等键。
  const uncertain = 'conflict-unknown-response'
  let originalKey = ''
  let originalBody = ''
  const actionsURL = (url: URL) => url.pathname === actionsPath
  await page.route(actionsURL, async route => {
    if (route.request().method() !== 'POST') { await route.continue(); return }
    originalKey = route.request().headers()['idempotency-key']
    originalBody = route.request().postData()!
    const response = await route.fetch()
    expect(response.status()).toBe(200)
    await route.abort('failed')
  })
  await input.fill(uncertain)
  await submit.click()
  await expect(page.getByText(/请先核对操作结果，再决定是否重试/)).toBeVisible()
  await expect(input).toHaveValue(uncertain)
  const committed = await page.request.get(detailPath, { headers })
  const committedVersion = (await committed.json()).data.row_version
  await page.unroute(actionsURL)
  await refresh.click()
  await expect(submit).toBeEnabled()
  const replay = page.waitForResponse(response => new URL(response.url()).pathname === actionsPath &&
    response.request().method() === 'POST')
  await submit.click()
  const response = await replay
  expect(response.status()).toBe(200)
  expect(response.request().headers()['idempotency-key']).toBe(originalKey)
  expect(response.request().postData()).toBe(originalBody)
  const after = await page.request.get(detailPath, { headers })
  expect((await after.json()).data.row_version).toBe(committedVersion)
  await expect(page.getByText(uncertain, { exact: true })).toHaveCount(1)
})

async function verifyAuditor(page: Page, browser: Browser) {
  const alertURL = page.url()
  const account = await page.evaluate(() => sessionStorage.getItem('X-NetSentinel-Account'))
  const headers = { Origin: new URL(alertURL).origin, 'X-NetSentinel-Account': account! }
  const session = await page.request.get('/api/v1/auth/me', { headers })
  const password = process.env.NETSENTINEL_E2E_PASSWORD!
  const created = await page.request.post('/api/v1/users', {
    headers: { ...headers, 'X-CSRF-Token': (await session.json()).data.csrf_token },
    data: { username: 'browser_auditor', password, role: 'auditor' },
  })
  expect(created.status()).toBe(201)
  const context = await browser.newContext({ baseURL: process.env.NETSENTINEL_E2E_ORIGIN })
  try {
    const audit = await context.newPage()
    await audit.goto('/')
    await audit.getByRole('textbox', { name: '用户名', exact: true }).fill('browser_auditor')
    await audit.getByRole('textbox', { name: '密码', exact: true }).fill(password)
    await audit.getByRole('button', { name: '登录', exact: true }).click()
    await expect(audit.getByRole('heading', { name: '工作台', exact: true })).toBeVisible()
    await audit.getByRole('link', { name: '我的', exact: true }).click()
    await expect(audit.getByText('暂无由你负责的告警。')).toBeVisible()
    await expect(audit.getByRole('link', { name: '查看待认领告警' })).toHaveCount(0)
    await audit.goto(alertURL)
    await expect(audit.getByText(/核验依据与时间线/)).toBeVisible()
    await expect(audit.getByRole('heading', { name: '建议处置' })).toBeVisible()
    await expect(audit.getByRole('button', { name: /开始调查|取消调查|填入备注/ })).toHaveCount(0)
    await audit.getByRole('button', { name: '打开工作台助手' }).click()
    const assistant = audit.getByRole('dialog', { name: '工作台助手' })
    await expect(assistant.getByText(/当前账号仅可查询/)).toBeVisible()
    await expect(assistant.getByRole('button', { name: '批量认领' })).toHaveCount(0)
    await assistant.locator('summary').click()
    await expect(assistant.getByText(/prepare_/)).toHaveCount(0)
  } finally { await context.close() }
}

test('转派后的 403 刷新仅恢复最新只读状态', async ({ page, browser }) => {
  await page.goto('/alerts')
  await page.getByRole('row').filter({ hasText: 'R-001' }).getByRole('link', { name: '查看告警证据' }).click()
  await expect(page.getByText(/状态：已认领.*负责人：browser_admin/)).toBeVisible()
  const alertId = new URL(page.url()).pathname.split('/').at(-1)!
  const detailPath = '/api/v1/alerts/' + alertId
  const account = await page.evaluate(() => sessionStorage.getItem('X-NetSentinel-Account'))
  const headers = { Origin: new URL(page.url()).origin, 'X-NetSentinel-Account': account! }
  const session = await page.request.get('/api/v1/auth/me', { headers })
  expect(session.ok()).toBe(true)
  const csrf = (await session.json()).data.csrf_token as string
  const password = process.env.NETSENTINEL_E2E_PASSWORD!
  const created = await page.request.post('/api/v1/users', {
    headers: { ...headers, 'X-CSRF-Token': csrf },
    data: { username: 'browser_analyst', password, role: 'analyst' },
  })
  expect(created.status()).toBe(201)
  const analystId = (await created.json()).data.id as string

  async function assign(assignee: string, reason: string) {
    const detail = await page.request.get(detailPath, { headers })
    expect(detail.ok()).toBe(true)
    const version = (await detail.json()).data.row_version as number
    const response = await page.request.post(detailPath + '/assign', {
      headers: { ...headers, 'X-CSRF-Token': csrf, 'Idempotency-Key': reason },
      data: { assignee_id: assignee, reason, row_version: version },
    })
    expect(response.status()).toBe(200)
  }
  await assign(analystId, 'browser-assign-analyst')

  const context = await browser.newContext({ baseURL: process.env.NETSENTINEL_E2E_ORIGIN })
  try {
    const analyst = await context.newPage()
    // 登录后立即建立长轮询，须提前拦截首个订阅，才能用转派前的页面验证真实 403。
    await analyst.route('**/api/v1/changes*', () => {})
    await analyst.goto('/')
    await analyst.getByRole('textbox', { name: '用户名', exact: true }).fill('browser_analyst')
    await analyst.getByRole('textbox', { name: '密码', exact: true }).fill(password)
    await analyst.getByRole('button', { name: '登录', exact: true }).click()
    await expect(analyst.getByRole('heading', { name: '工作台', exact: true })).toBeVisible()
    await analyst.getByRole('link', { name: '我负责的', exact: true }).click()
    await expect(analyst).toHaveURL('/me?status=acknowledged')
    await analyst.getByRole('link', { name: '查看告警证据' }).click()
    await expect(analyst.getByText('browser_admin → browser_analyst')).toBeVisible()
    await expect(analyst.getByText(/状态：已认领.*负责人：browser_analyst/)).toBeVisible()
    const input = analyst.getByRole('textbox', { name: /备注内容/ })
    const submit = analyst.getByRole('button', { name: '追加备注', exact: true })
    await input.fill('browser-forbidden-comment')
    await assign(account!, 'browser-assign-admin')
    const rejected = analyst.waitForResponse(response => new URL(response.url()).pathname === detailPath + '/actions' &&
      response.request().method() === 'POST')
    await submit.click()
    expect((await rejected).status()).toBe(403)
    await expect(analyst.getByText(/请点击“刷新状态并保留输入”，核对当前负责人和处置权限/)).toBeVisible()
    await expect(submit).toBeDisabled()
    await expect(input).toHaveValue('browser-forbidden-comment')
    await analyst.getByRole('button', { name: '刷新状态并保留输入', exact: true }).click()
    await expect(analyst.getByText('已读取最新负责人和状态，当前没有处置权限。', { exact: true })).toBeVisible()
    await expect(analyst.getByText(/状态：已认领.*负责人：browser_admin/)).toBeVisible()
    await expect(input).toHaveCount(0)
    await expect(submit).toHaveCount(0)
    await expect(analyst.getByText('browser-forbidden-comment', { exact: true })).toHaveCount(0)
    await analyst.getByRole('link', { name: '返回我的告警' }).click()
    await expect(analyst.getByText('没有符合当前条件的告警。')).toBeVisible()
  } finally { await context.close() }

  // 复用管理员会话，避免为新的合成批次多登录一次。
  await test.step('助手批量认领，取消后无写入，回执中断只重试原条目', async () => {
    await page.unroute('**/api/v1/changes*')
    const raw = await readFile(resolve('../Documentation/Testing/ManualBrowserTests/01-shift-ssh.log'), 'utf8')
    const imported = await page.request.post('/api/v1/datasets', {
      headers: { ...headers, 'X-CSRF-Token': csrf },
      multipart: {
        config: JSON.stringify({ format: 'ssh_rfc3339', source_host: 'lab-batch' }),
        file: { name: 'batch.log', mimeType: 'text/plain', buffer: Buffer.from(raw.replaceAll('lab-gateway', 'lab-batch')) },
      },
    })
    expect(imported.status()).toBe(201)
    await expect.poll(async () => (await (await page.request.get('/api/v1/alerts?status=open', { headers })).json()).data.total).toBe(2)
    await verifyBatchClaim(page, headers)
  })
  await test.step('已认领告警可从账号菜单查看并分页', async () => {
    await page.setViewportSize({ width: 1440, height: 960 })
    await page.emulateMedia({ colorScheme: 'light' })
    await page.goto('/me?limit=1')
    await page.getByRole('button', { name: '下一页' }).click()
    await expect(page).toHaveURL('/me?limit=1&offset=1')
    await expect(page.getByText('2—2 条')).toBeVisible()
    const list = await page.request.get('/api/v1/alerts?source_host=lab-batch', { headers })
    const alerts = (await list.json()).data.items
    for (const [index, action, reason] of [[0, 'close', '已核实为授权操作。'], [1, 'false_positive', '演练账号的预期重试。']] as const) {
      const item = alerts[index]
      const result = await page.request.post('/api/v1/alerts/' + item.id + '/actions', {
        headers: { ...headers, 'X-CSRF-Token': csrf, 'Idempotency-Key': 'browser-mine-' + action },
        data: { action, reason, row_version: item.row_version },
      })
      expect(result.status()).toBe(200)
      await page.getByRole('link', { name: action === 'close' ? '已关闭' : '误报', exact: true }).click()
      const link = page.getByRole('link', { name: '查看告警证据' })
      await expect(link).toHaveAttribute('href', new RegExp('/alerts/' + item.id))
      await link.click()
      const latest = page.getByRole('region', { name: '处置历史' }).getByRole('listitem').first()
      await expect(latest).toContainText(reason)
      await expect(latest).not.toContainText('负责人')
      await page.getByRole('link', { name: '返回我的告警' }).click()
    }
    await page.getByRole('button', { name: 'browser_admin 账号菜单' }).click()
    await page.getByRole('menuitem', { name: '我的告警' }).click()
    await expect(page).toHaveURL('/me')
    await expect(page.getByRole('link', { name: '查看告警证据' })).toHaveCount(4)
    await expect(page.getByRole('group', { name: '告警列表批量操作' })).toHaveCount(0)
    const screenshots = process.env.NETSENTINEL_E2E_SCREENSHOTS
    if (screenshots) await page.screenshot({ path: resolve(screenshots, 'mine-desktop.png') })
    await page.getByRole('region', { name: 'lab-gateway · 告警列表' })
      .getByRole('row').filter({ hasText: 'R-001' }).getByRole('link', { name: '查看告警证据' }).click()
    const history = page.getByRole('region', { name: '处置历史' })
    await page.getByRole('textbox', { name: /备注内容/ }).fill('已核对交接记录。')
    await page.getByRole('button', { name: '追加备注', exact: true }).click()
    await expect(history.getByRole('listitem').first()).toContainText('已核对交接记录。')
    await history.getByRole('button', { name: '下一页' }).press('Enter')
    await expect(history.getByRole('heading')).toBeFocused()
    await expect(history.getByText('未认领 → browser_admin')).toBeVisible()
    await history.getByRole('button', { name: '上一页' }).press('Enter')
    await expect(history.getByRole('listitem').first()).toContainText('已核对交接记录。')
  })
  await test.step('后续日志缺失时仍说明已经发生的事和补查办法', async () => {
    const raw = await readFile(resolve('../Documentation/Testing/ManualBrowserTests/01-shift-ssh.log'), 'utf8')
    const file = raw.split('\n').slice(0, 9).join('\n').replaceAll('lab-gateway', 'lab-short') + '\n'
    const imported = await page.request.post('/api/v1/datasets', {
      headers: { ...headers, 'X-CSRF-Token': csrf },
      multipart: {
        config: JSON.stringify({ format: 'ssh_rfc3339', source_host: 'lab-short' }),
        file: { name: 'short.log', mimeType: 'text/plain', buffer: Buffer.from(file) },
      },
    })
    expect(imported.status()).toBe(201)
    await expect.poll(async () => (await (await page.request.get('/api/v1/alerts?source_host=lab-short', { headers })).json()).data.total).toBe(1)
    await page.goto('/alerts?source_host=lab-short')
    await page.getByRole('link', { name: '查看告警证据' }).click()
    const section = page.getByRole('region', { name: 'Agent 调查', exact: true })
    await section.getByRole('button', { name: '开始调查' }).click()
    await expect(section.getByText('待补充日志', { exact: true })).toBeVisible()
    await expect(section.locator('.investigation-story')).toContainText(/失败了 5 次.*日志止于.*建议处置.*补充告警后 15 分钟/)
    await expect(section.getByRole('button', { name: '重试调查' })).toBeEnabled()
    const screenshots = process.env.NETSENTINEL_E2E_SCREENSHOTS
    if (screenshots) await section.screenshot({ path: resolve(screenshots, 'agent-missing.png') })
  })
})

async function verifyBatchClaim(page: Page, headers: Record<string, string>) {
  const errors: string[] = []
  page.on('pageerror', error => errors.push(error.message))
  page.on('console', msg => { if (['error', 'warning'].includes(msg.type())) errors.push(msg.text()) })
  const screenshots = process.env.NETSENTINEL_E2E_SCREENSHOTS
  await page.goto('/alerts?status=open')
  await expect(page).toHaveTitle(/告警/)
  await expect(page).toHaveURL('/alerts?status=open')
  await expect(page.getByText('符合条件的告警共 2 条')).toBeVisible()
  const trigger = page.getByRole('button', { name: '打开工作台助手' })
  await trigger.press('Enter')
  const panel = page.getByRole('dialog', { name: '工作台助手' })
  await panel.getByRole('button', { name: '批量认领', exact: true }).press('Enter')
  const preview = panel.getByRole('region', { name: '待确认批量操作' })
  const checkAll = preview.getByRole('checkbox', { name: '全选可操作项' })
  await expect(preview.getByRole('button', { name: '确认认领告警（0）' })).toBeDisabled()
  await preview.getByRole('checkbox', { name: /选择告警/ }).first().press('Space')
  await expect(preview.getByRole('button', { name: '确认认领告警（1）' })).toBeEnabled()
  await preview.getByRole('button', { name: '取消' }).press('Enter')
  await expect(panel.getByText('已取消，未提交操作。')).toBeVisible()
  await panel.getByRole('button', { name: '新对话' }).click()
  await panel.getByRole('button', { name: '告警研判' }).click()
  await panel.getByRole('button', { name: '认领这些告警' }).click()
  await expect(preview.getByRole('checkbox', { name: /选择告警/ })).toHaveCount(2)
  await expect(preview.getByText(/已跳过/)).toHaveCount(2)
  await preview.getByRole('button', { name: '取消' }).click()
  await panel.getByRole('button', { name: '批量认领', exact: true }).click()
  await checkAll.press('Space')
  const confirm = preview.getByRole('button', { name: '确认认领告警（2）' })
  await expect(confirm).toBeEnabled()
  await expect(page.locator('vite-error-overlay')).toHaveCount(0)
  if (screenshots) await page.screenshot({ path: resolve(screenshots, 'batch-desktop.png') })
  await page.setViewportSize({ width: 375, height: 812 })
  await page.emulateMedia({ colorScheme: 'dark' })
  await expect(confirm).toBeInViewport()
  expect(await panel.evaluate(node => node.scrollWidth <= node.clientWidth)).toBe(true)
  if (screenshots) await page.screenshot({ path: resolve(screenshots, 'batch-mobile.png') })
  expect(errors).toEqual([])
  const keys: string[] = []
  const urls: string[] = []
  await page.route('**/api/v1/alerts/*/claim', async route => {
    keys.push(route.request().headers()['idempotency-key'])
    urls.push(route.request().url())
    const response = await route.fetch()
    expect(response.status()).toBe(200)
    if (keys.length === 2) await route.abort('failed')
    else await route.fulfill({ response })
  })
  await confirm.press('Enter')
  await expect(preview.getByRole('alert')).toContainText('待核对 1 条')
  if (screenshots) await page.screenshot({ path: resolve(screenshots, 'batch-interrupted.png') })
  await preview.getByRole('button', { name: '仅重试待核对项（1）' }).press('Enter')
  await expect(panel.getByText('已完成 2 条，失败 0 条，未提交 0 条。')).toBeVisible()
  expect(keys).toHaveLength(3)
  expect(keys[0]).not.toBe(keys[1])
  expect(keys[1]).toBe(keys[2])
  expect(urls[1]).toBe(urls[2])
  for (const url of new Set(urls)) {
    const actions = await page.request.get(url.replace(/claim$/, 'actions'), { headers })
    expect((await actions.json()).data.items).toMatchObject([{ action: 'claim', row_version: 2 }])
  }
  await page.reload()
  await trigger.click()
  await expect(panel.getByText(/本轮曾生成操作预览/)).toHaveCount(2)
  await expect(preview).toHaveCount(0)
}
