import { renderToStaticMarkup } from 'react-dom/server'
import { expect, it, vi } from 'vitest'
import { ConnectionFields, connectionDraft, normalizeAccess } from './ConnectionFields'
import { SourceJSON } from './SourceJSON'

it.each([undefined, {}, { targets: null, host_keys: null, client_keys: null },
  { targets: '错误类型', host_keys: [null, 1], client_keys: {} }])('不完整选项可安全显示补全提示：%j', raw => {
  const access = normalizeAccess(raw)
  expect(access).toEqual({ targets: [], host_keys: [], client_keys: [] })
  const html = renderToStaticMarkup(<ConnectionFields draft={connectionDraft()} access={access} invalid="" onChange={vi.fn()} />)
  expect(html).toContain('缺少固定主机公钥')
  expect(html).toContain('缺少客户端私钥')
  expect(html).toContain('请部署者核对授权目录挂载')
  const json = renderToStaticMarkup(<SourceJSON raw="[]" entries={[]} error="" invalid="" access={access} onChange={vi.fn()} onSelect={vi.fn()} />)
  expect(json).toContain('可用公钥有 无')
  expect(json).toContain('可用私钥有 无')
})

it('合法选项保持名称与顺序，混入非法元素不会传入下拉框', () => {
  expect(normalizeAccess({ targets: ['192.0.2.1:22'], host_keys: ['host.pub', null], client_keys: ['client'] }))
    .toEqual({ targets: ['192.0.2.1:22'], host_keys: ['host.pub'], client_keys: ['client'] })
})
