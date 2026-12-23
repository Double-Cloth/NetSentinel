import { test, expect } from '@playwright/test'

test('飞书配置 409 后清理凭据，读取失败保持锁定并按新版本保留非敏感选择', async ({ page }, info) => {
  await page.goto('/')
  await page.getByRole('textbox', { name: '用户名', exact: true }).fill('browser_admin')
  await page.getByRole('textbox', { name: '密码', exact: true }).fill(process.env.NETSENTINEL_E2E_PASSWORD!)
  await page.getByRole('button', { name: '登录', exact: true }).click()
  await expect(page.getByRole('heading', { name: '工作台', exact: true })).toBeVisible()
  await page.route('**/api/v1/changes*', () => {})
  let config = { revision: 1, enabled: true, configured: true, secret_configured: true, key_available: true,
    severities: ['high'], detection_types: ['count'], webhook_masked: 'synthetic robot v1' }
  let failRead = false
  const writes: Record<string, unknown>[] = []
  // 通知接口全部使用合成响应，不保存真实凭据，也不会触发远端机器人。
  await page.route('**/api/v1/notifications/config', async route => {
    if (route.request().method() === 'GET') {
      await route.fulfill(failRead ? { status: 503, json: { error: { code: 'SYNTHETIC', message: '合成配置读取失败' } } }
        : { json: { data: config } })
      return
    }
    const body = route.request().postDataJSON()
    writes.push(body)
    if (writes.length === 1) {
      config = { ...config, revision: 2, enabled: false, severities: ['low'], detection_types: ['sequence'], webhook_masked: 'synthetic robot v2' }
      failRead = true
      await route.fulfill({ status: 409, json: { error: { code: 'VERSION_CONFLICT', message: '合成配置版本冲突' } } })
    } else {
      config = { ...config, revision: 3, enabled: body.enabled, severities: body.severities, detection_types: body.detection_types }
      await route.fulfill({ json: { data: config } })
    }
  })
  await page.goto('/settings/notifications')
  await page.getByRole('button', { name: '编辑配置', exact: true }).click()
  await page.getByRole('button', { name: '更换Webhook 地址', exact: true }).click()
  await page.locator('#notify-webhook').fill('https://open.feishu.cn/open-apis/bot/v2/hook/synthetic-259')
  await page.getByRole('button', { name: '更换签名密钥', exact: true }).click()
  await page.locator('#notify-secret').fill('synthetic-secret-259')
  await page.getByRole('checkbox', { name: '保存时删除原签名密钥', exact: true }).check()
  await page.getByRole('checkbox', { name: '高危', exact: true }).uncheck()
  await page.getByRole('checkbox', { name: '严重', exact: true }).check()
  const save = page.getByRole('button', { name: '保存通知配置', exact: true })
  await save.click()
  await page.getByRole('dialog', { name: '保存通知配置', exact: true }).getByRole('button', { name: '保存通知配置', exact: true }).click()
  await expect(page.getByText(/通知配置存在版本冲突/)).toBeVisible()
  await expect(save).toBeDisabled()
  await expect(page.locator('#notify-webhook')).toHaveValue('••••••••••••••••')
  await expect(page.locator('#notify-secret')).toHaveValue('••••••••••••••••')
  await expect(page.getByRole('checkbox', { name: '保存时删除原签名密钥', exact: true })).not.toBeChecked()
  const recover = page.getByRole('button', { name: '读取最新配置并保留选择', exact: true })
  await recover.click()
  await expect(page.getByText('合成配置读取失败', { exact: true })).toBeVisible()
  await expect(save).toBeDisabled()
  await expect(page.getByRole('checkbox', { name: '严重', exact: true })).toBeChecked()
  failRead = false
  await recover.press('Enter')
  await expect(page.getByText(/已读取最新配置 v2/)).toBeVisible()
  await expect(page.getByRole('checkbox', { name: '严重', exact: true })).toBeChecked()
  await expect(page.getByRole('checkbox', { name: '事件序列', exact: true })).toBeChecked()
  await expect(page.getByRole('checkbox', { name: '启用飞书通知', exact: true })).not.toBeChecked()
  await expect(save).toBeEnabled()
  await page.screenshot({ path: info.outputPath('notification-recovery-desktop.png'), fullPage: true, animations: 'disabled' })
  await page.setViewportSize({ width: 375, height: 812 })
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true)
  await page.screenshot({ path: info.outputPath('notification-recovery-mobile.png'), fullPage: true, animations: 'disabled' })
  await save.press('Enter')
  await expect(page.getByText('已保存配置 v3。', { exact: true })).toBeVisible()
  expect(writes).toHaveLength(2)
  expect(writes[1]).toEqual({ revision: 2, enabled: false, severities: ['critical'], detection_types: ['sequence'],
    webhook: '', secret: '', clear_secret: false })
})
