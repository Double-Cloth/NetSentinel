import { renderToStaticMarkup } from 'react-dom/server'
import { expect, it, vi } from 'vitest'
import { ConnectionFields, connectionDraft, normalizeAccess, type Access } from './ConnectionFields'
import { SourceJSON } from './SourceJSON'
import { AuthorizationReadiness } from './AuthorizationReadiness'

it.each([undefined, {}, { targets: null, host_keys: null, client_keys: null },
  { targets: '错误类型', host_keys: [null, 1], client_keys: {} }])('不完整选项可安全显示补全提示：%j', raw => {
  const access = normalizeAccess(raw)
  expect(access).toEqual({ targets: [], host_keys: [], client_keys: [] })
  // 直接模拟旧服务的原始响应，避免只测试已经归一化的数据。
  const legacy = raw as unknown as Access
  const html = renderToStaticMarkup(<ConnectionFields draft={connectionDraft()} access={legacy} invalid="" onChange={vi.fn()} />)
  expect(html).toContain('缺少固定主机公钥')
  expect(html).toContain('缺少客户端私钥')
  expect(html).toContain('请部署者核对授权目录挂载')
  const json = renderToStaticMarkup(<SourceJSON raw="[]" entries={[]} error="" invalid="" access={legacy} onChange={vi.fn()} onSelect={vi.fn()} />)
  expect(json).toContain('可用公钥有 无')
  expect(json).toContain('可用私钥有 无')
})

it('表单和 JSON 模式共用缺少密钥提示与保留输入的刷新入口', () => {
  const html = renderToStaticMarkup(<AuthorizationReadiness access={{ targets:['192.0.2.0/24:22'], host_keys:[], client_keys:[] }} loading={false} onRefresh={vi.fn()} />)
  expect(html).toContain('固定主机公钥、客户端私钥')
  expect(html).toContain('重启 API')
  expect(html).toContain('刷新连接授权选项')
  expect(html).toContain('刷新保留当前表单和 JSON 输入')
})

it('合法选项保持名称与顺序，混入非法元素不会传入下拉框', () => {
  expect(normalizeAccess({ targets: ['192.0.2.1:22'], host_keys: ['host.pub', null], client_keys: ['client'] }))
    .toEqual({ targets: ['192.0.2.1:22'], host_keys: ['host.pub'], client_keys: ['client'] })
})
