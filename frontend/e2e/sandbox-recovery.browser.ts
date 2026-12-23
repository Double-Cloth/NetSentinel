import { test, expect } from '@playwright/test'
import { resolve } from 'node:path'

test('沙箱读取失败、来源变化与明确放弃不会隐式重复排队', async ({ page }, info) => {
  await page.goto('/')
  await page.getByRole('textbox', { name: '用户名', exact: true }).fill('browser_admin')
  await page.getByRole('textbox', { name: '密码', exact: true }).fill(process.env.NETSENTINEL_E2E_PASSWORD!)
  await page.getByRole('button', { name: '登录', exact: true }).click()
  await expect(page.getByRole('heading', { name: '工作台', exact: true })).toBeVisible()
  await page.goto('/datasets')
  await page.getByRole('button', { name: '补录授权日志', exact: true }).click()
  const upload = page.getByRole('dialog', { name: '补录授权日志' })
  await upload.getByRole('textbox', { name: '来源主机（必填）', exact: true }).fill('lab-gateway')
  await upload.locator('input[type=file]').setInputFiles(resolve('../Documentation/Testing/ManualBrowserTests/01-shift-ssh.log'))
  await upload.getByRole('button', { name: '补录文件', exact: true }).click()
  await expect(upload.getByRole('status')).toContainText('有效 9 行，异常 0 行，忽略 1 行')
  await upload.getByRole('link', { name: '查看本次数据集', exact: true }).click()

  // 登录、补录使用隔离服务；仅模拟沙箱受理与读取故障，绝不发布业务告警。
  await page.route('**/api/v1/changes*', () => {})
  let submissions = 0
  let state: 'unread' | 'running' | 'succeeded' | 'expired' = 'unread'
  let input: { dataset_id: string; spec: unknown }
  const task = () => ({ id: 'synthetic-sandbox-' + submissions, dataset_id: input.dataset_id, status: state === 'succeeded' ? 'succeeded' : 'running',
    snapshot: { rule: { spec: input.spec } }, findings: [], stats: {}, created_at_us: 1, expires_at_us: 86400000001 })
  await page.route('**/api/v1/rules/sandbox', async route => {
    submissions++
    input = route.request().postDataJSON()
    await route.fulfill({ status: 202, json: { data: { ...task(), status: 'queued' } } })
  })
  await page.route('**/api/v1/rules/sandbox/synthetic-sandbox-*', route => state === 'unread' || state === 'expired'
    ? route.fulfill({ status: state === 'expired' ? 404 : 503, json: { error: { code: 'SYNTHETIC', message: '合成读取失败' } } })
    : route.fulfill({ json: { data: task() } }))
  await page.goto('/rules/new')
  await page.getByText('编辑 JSON', { exact: true }).click()
  const raw = JSON.stringify({ schema_version: 1, rule_id: 'SANDBOX-RECOVERY', name: '恢复试跑', source: 'ssh', type: 'count', severity: 'high',
    group_by: ['source_host'], window_seconds: 300, threshold: 5, where: { field: 'kind', op: 'eq', value: 'ssh.auth_failed' } })
  await page.getByRole('textbox', { name: '规则 JSON（必填）', exact: true }).fill(raw)
  async function selectDataset() {
    const selector = page.getByRole('combobox', { name: '试跑数据集（必选）', exact: true })
    await selector.click()
    await expect(page.getByText(/lab-gateway · 9 条事件/)).toBeVisible()
    await selector.press('ArrowDown')
    await selector.press('Enter')
  }
  await selectDataset()
  const run = page.getByRole('button', { name: /运行候选规则|正在试跑…/ })
  await run.click()
  await expect(page.getByText('合成读取失败', { exact: false })).toBeVisible()
  await expect(run).toBeDisabled()
  await page.getByRole('textbox', { name: '规则 JSON（必填）', exact: true }).fill(raw.replace('"ssh"', '"nginx"'))
  await expect(page.getByRole('link', { name: '打开本次试跑结果（可刷新恢复）' })).toBeVisible()
  await expect(run).toBeDisabled()
  expect(submissions).toBe(1)
  state = 'running'
  await page.getByRole('button', { name: '重新加载', exact: true }).click()
  await expect(page.getByText(/运行中 · 到期时间/)).toBeVisible()
  await expect(run).toBeDisabled()
  state = 'unread'
  await expect(page.getByText(/当前显示上次成功读取的数据/)).toBeVisible()
  await expect(run).toBeDisabled()
  state = 'succeeded'
  await expect(page.getByText('候选规则未产生命中。请结合规则、输入和匹配统计判断。')).toBeVisible()
  expect(submissions).toBe(1)
  await page.getByRole('textbox', { name: '规则 JSON（必填）', exact: true }).fill(raw)
  await selectDataset()
  state = 'expired'
  await run.click()
  await expect(page.getByText('合成读取失败', { exact: false })).toBeVisible()
  await expect(run).toBeDisabled()
  await page.getByRole('button', { name: '放弃跟踪本次试跑', exact: true }).click()
  await page.getByRole('button', { name: '取消', exact: true }).click()
  await expect(run).toBeDisabled()
  await page.setViewportSize({ width: 375, height: 812 })
  await page.getByRole('button', { name: '放弃跟踪本次试跑', exact: true }).press('Enter')
  await page.getByRole('button', { name: '放弃跟踪', exact: true }).click()
  await expect(run).toBeEnabled()
  expect(submissions).toBe(2)
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true)
  await page.screenshot({ path: info.outputPath('sandbox-recovery-mobile.png'), animations: 'disabled' })
})
