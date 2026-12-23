import { test, expect } from '@playwright/test'

test('注册审核真实版本冲突后保留选择，读取失败不解除锁定，关闭审核仍须确认', async ({ page }, info) => {
  await page.goto('/')
  await page.getByRole('textbox', { name: '用户名', exact: true }).fill('browser_admin')
  await page.getByRole('textbox', { name: '密码', exact: true }).fill(process.env.NETSENTINEL_E2E_PASSWORD!)
  await page.getByRole('button', { name: '登录', exact: true }).click()
  await expect(page.getByRole('heading', { name: '工作台', exact: true })).toBeVisible()
  await page.route('**/api/v1/changes*', () => {})
  let failRead = false
  const path = '/api/v1/registration-settings'
  await page.route('**/api/v1/registration-settings', route => route.request().method() === 'GET' && failRead
    ? route.fulfill({ status: 503, json: { error: { code: 'SYNTHETIC', message: '合成审核读取失败' } } }) : route.continue())
  const writes: { row_version: number; require_approval: boolean }[] = []
  page.on('request', request => {
    if (new URL(request.url()).pathname === path && request.method() === 'PATCH') writes.push(request.postDataJSON())
  })
  await page.goto('/settings')
  const choice = page.getByRole('checkbox', { name: '新注册账号需要管理员审核后才能登录', exact: true })
  await expect(choice).toBeChecked()
  await choice.uncheck()
  const account = await page.evaluate(() => sessionStorage.getItem('X-NetSentinel-Account'))
  const headers = { Origin: new URL(page.url()).origin, 'X-NetSentinel-Account': account! }
  const session = await page.request.get('/api/v1/auth/me', { headers })
  const csrf = (await session.json()).data.csrf_token as string
  const current = await page.request.get(path, { headers })
  let settings = (await current.json()).data as { row_version: number; require_approval: boolean }
  // 用独立 API 调用模拟原页面未观察到的设置变化；真实 PATCH/GET 仍由隔离后端处理。
  for (const require_approval of [false, true]) {
    const changed = await page.request.patch(path, { headers: { ...headers, 'X-CSRF-Token': csrf },
      data: { row_version: settings.row_version, require_approval } })
    expect(changed.status()).toBe(200)
    settings = (await changed.json()).data
  }
  const save = page.getByRole('button', { name: '保存审核设置', exact: true })
  await save.click()
  await page.getByRole('dialog', { name: '关闭审核', exact: true }).getByRole('button', { name: '取消', exact: true }).click()
  expect(writes).toHaveLength(0)
  await expect(choice).not.toBeChecked()
  const rejected = page.waitForResponse(response => new URL(response.url()).pathname === path && response.request().method() === 'PATCH')
  await save.click()
  await page.getByRole('dialog', { name: '关闭审核', exact: true }).getByRole('button', { name: '关闭审核', exact: true }).click()
  expect((await rejected).status()).toBe(409)
  await expect(save).toBeDisabled()
  await expect(choice).not.toBeChecked()
  failRead = true
  const recover = page.getByRole('button', { name: '读取最新设置并保留选择', exact: true })
  await recover.click()
  await expect(page.getByText(/合成审核读取失败/)).toBeVisible()
  await expect(save).toBeDisabled()
  await expect(choice).not.toBeChecked()
  failRead = false
  await recover.press('Enter')
  await expect(page.getByText(/已读取最新审核设置：开启/)).toBeVisible()
  await expect(save).toBeEnabled()
  await expect(choice).not.toBeChecked()
  await page.screenshot({ path: info.outputPath('registration-recovery-desktop.png'), fullPage: true, animations: 'disabled' })
  await page.setViewportSize({ width: 375, height: 812 })
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true)
  await page.screenshot({ path: info.outputPath('registration-recovery-mobile.png'), fullPage: true, animations: 'disabled' })
  await save.press('Enter')
  await page.getByRole('dialog', { name: '关闭审核', exact: true }).getByRole('button', { name: '取消', exact: true }).click()
  expect(writes).toHaveLength(1)
  const accepted = page.waitForResponse(response => new URL(response.url()).pathname === path && response.request().method() === 'PATCH')
  await save.click()
  await page.getByRole('dialog', { name: '关闭审核', exact: true }).getByRole('button', { name: '关闭审核', exact: true }).click()
  expect((await accepted).status()).toBe(200)
  await expect(page.getByText('注册审核已关闭。', { exact: true })).toBeVisible()
  expect(writes).toHaveLength(2)
  expect(writes[1]).toEqual({ row_version: settings.row_version, require_approval: false })
  expect(writes[1].row_version).toBeGreaterThan(writes[0].row_version)
  const persisted = await page.request.get(path, { headers })
  const saved = (await persisted.json()).data
  expect(saved.require_approval).toBe(false)
  // 恢复隔离库的默认审核策略，避免影响同一回归进程的其他用例。
  const restored = await page.request.patch(path, { headers: { ...headers, 'X-CSRF-Token': csrf },
    data: { row_version: saved.row_version, require_approval: true } })
  expect(restored.status()).toBe(200)
})
