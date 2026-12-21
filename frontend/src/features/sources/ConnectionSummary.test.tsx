import { renderToStaticMarkup } from 'react-dom/server'
import { expect, it } from 'vitest'
import { ConnectionSummary } from './ConnectionSummary'

it('未配置连接时给出下一步，不显示空白或假地址', () => {
  expect(renderToStaticMarkup(<ConnectionSummary />)).toContain('尚无可展示的连接配置')
})

it('摘要安全展示实际 IPv6 与长路径，不包含编辑输入或密钥内容', () => {
  const html = renderToStaticMarkup(<ConnectionSummary connection={{ address:'[2001:db8::1]:2222', user:'<synthetic>',
    log_path:'/export/ssh.log', generation_path:'/export/generation', host_key_file:'host.pub', private_key_file:'client' }} />)
  expect(html).toContain('[2001:db8::1]:2222')
  expect(html).toContain('&lt;synthetic&gt;')
  expect(html).not.toMatch(/<input|<textarea|PRIVATE KEY/)
})
