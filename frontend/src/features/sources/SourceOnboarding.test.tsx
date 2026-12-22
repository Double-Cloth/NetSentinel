import { renderToStaticMarkup } from 'react-dom/server'
import { expect, it } from 'vitest'
import { SourceOnboarding } from './SourceOnboarding'
import type { Source } from './source'

it.each([
  ['pending', false, null, '配置 SFTP 连接'],
  ['disabled', false, null, '测试连接并核对预览'],
  ['uncollected', true, null, '启用不代表日志已成功入库'],
  ['healthy', true, 1, '结合最近成功时间'],
  ['failed', true, 1, '先核对失败记录和断点'],
] as const)('接入引导依据实际状态而非固定成功：%s', (health, enabled, time, message) => {
  const html = renderToStaticMarkup(<SourceOnboarding source={{ health, enabled, last_success_at_us: time } as Source} />)
  expect(html).toContain(message)
  expect(html).toContain('测试不产生批次')
})

it('已删除来源不再提供接入步骤', () => {
  expect(renderToStaticMarkup(<SourceOnboarding source={{ health:'deleted', enabled:false, last_success_at_us:null }} />)).toBe('')
})
