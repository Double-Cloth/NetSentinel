import { renderToStaticMarkup } from 'react-dom/server'
import { afterEach, expect, it, vi } from 'vitest'
import * as business from '../../shared/api/business'
import type { Session } from '../../shared/api/session'
import { RegistrationSettingsPanel } from './RegistrationSettingsPanel'

afterEach(() => vi.restoreAllMocks())
const session = { csrf_token: 'synthetic' } as Session

it('展示已读取的审核状态和并发版本，表单使用实际选择', () => {
  vi.spyOn(business, 'useAPI').mockReturnValue({ data: { require_approval: false, row_version: 4 },
    loading: false, error: undefined, reload: vi.fn() })
  const html = renderToStaticMarkup(<RegistrationSettingsPanel session={session} />)
  expect(html).toContain('最近确认的审核设置：关闭 · 版本 4')
  expect(html).not.toContain('checked=""')
  expect(html).toContain('已有待审核账号仍需逐一审核')
})

it('读取失败的旧快照不能用于继续提交审核设置', () => {
  vi.spyOn(business, 'useAPI').mockReturnValue({ data: { require_approval: true, row_version: 1 },
    loading: false, error: '读取失败', reload: vi.fn() })
  const html = renderToStaticMarkup(<RegistrationSettingsPanel session={session} />)
  expect(html).toContain('重新加载')
  expect(html).toMatch(/<button[^>]*disabled=""[^>]*>[^]*?保存审核设置/)
})
