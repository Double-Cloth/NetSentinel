import { renderToStaticMarkup } from 'react-dom/server'
import { expect, it } from 'vitest'
import { SourceRecovery } from './SourceRecovery'

it.each([
  ['SOURCE_UNREACHABLE', '网络可达性'], ['SOURCE_AUTH_FAILED', '远端授权公钥'],
  ['SOURCE_HOST_KEY_MISMATCH', '不要关闭身份校验'], ['SOURCE_PATH_DENIED', '普通文件类型'],
  ['SOURCE_CURSOR_MISMATCH', '不要从头覆盖历史'], ['SOURCE_HANDOFF_MISMATCH', '不要删除历史'],
  ['SOURCE_EVENT_TIME_REGRESSED', '本批次未提交'], ['SOURCE_QUEUE_FULL', '断点未提交'],
  ['UNKNOWN_SYNTHETIC', '联系管理员按错误码和阶段核对'],
])('恢复建议按实际错误分类并保留原信息：%s', (code, advice) => {
  const html = renderToStaticMarkup(<SourceRecovery failure={{ code, phase:'pull', message:'合成失败原文' }} />)
  expect(html).toContain(code)
  expect(html).toContain('合成失败原文')
  expect(html).toContain(advice)
  if (['SOURCE_AUTH_FAILED', 'SOURCE_HOST_KEY_MISMATCH'].includes(code)) expect(html).toContain('重启 API')
})
it('没有失败时不显示恢复提示', () => {
  expect(renderToStaticMarkup(<SourceRecovery failure={null} />)).toBe('')
})
