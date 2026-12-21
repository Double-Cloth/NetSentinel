import { renderToStaticMarkup } from 'react-dom/server'
import { expect, it } from 'vitest'
import { ConnectionSummary } from './ConnectionSummary'

it('未提供摘要不等同于未授权，不引导无法执行的配置操作', () => {
  const html = renderToStaticMarkup(<ConnectionSummary />)
  expect(html).toContain('服务端未提供连接摘要')
  expect(html).not.toContain('请展开编辑区配置')
})

it('摘要安全展示实际 IPv6 与长路径，不包含编辑输入或密钥内容', () => {
  const html = renderToStaticMarkup(<ConnectionSummary connection={{ address:'[2001:db8::1]:2222', user:'<synthetic>',
    log_path:'/export/ssh.log', generation_path:'/export/generation', host_key_file:'host.pub', private_key_file:'client' }} />)
  expect(html).toContain('[2001:db8::1]:2222')
  expect(html).toContain('&lt;synthetic&gt;')
  expect(html).not.toMatch(/<input|<textarea|PRIVATE KEY/)
})
