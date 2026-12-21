import type { Source } from './source'

const guidance: Record<string, string> = {
  SOURCE_CONFIG_INVALID: '请部署者核对目标范围、只读授权目录和密钥文件。配置变更后重启 API，再测试连接。',
  SOURCE_CONFIG_CHANGED: '配置已更新，请读取最新设置后重新测试连接；本次执行没有发布批次。',
  SOURCE_UNREACHABLE: '检查来源进程、目标地址、端口及网络可达性，修复后测试连接或重试采集。',
  SOURCE_TIMEOUT: '检查来源响应、网络与读取负载。确认来源恢复后，从已有断点重试。',
  SOURCE_AUTH_FAILED: '请部署者核对只读账号、客户端私钥和远端授权公钥。若更新本地密钥文件，请重启 API 后再测试连接。',
  SOURCE_HOST_KEY_MISMATCH: '暂停操作并通过可信渠道核验主机身份。确认合法换钥后由部署者更新固定公钥并重启 API，再测试连接；不要关闭身份校验。',
  SOURCE_PATH_DENIED: '核对两份授权文件的读取权限、父目录和普通文件类型；不要以符号链接替代授权路径。',
  SOURCE_FILE_UNAVAILABLE: '核对日志及代次文件是否仍存在、路径是否正确。保留历史文件和断点。',
  SOURCE_GENERATION_INVALID: '停用此来源并核对代次标识及轮转协议，保留原日志与断点后再恢复。',
  SOURCE_GENERATION_CHANGED: '停用此来源并按受控轮转流程核对代次交接，保留原日志与断点。',
  SOURCE_HANDOFF_MISMATCH: '停用此来源，核对前代文件、交接声明及已提交断点，不要删除历史或直接跳过校验。',
  SOURCE_CURSOR_MISMATCH: '停用此来源，核对文件截断、替换及断点附近原文。保留原日志和断点，不要从头覆盖历史。',
  SOURCE_EVENT_TIME_REGRESSED: '核对新日志时间顺序与时区。本批次未提交；修正来源后再恢复，保留原始证据。',
  SOURCE_LINE_TOO_LONG: '检查原文是否缺少换行；单行上限为 64 KiB。修正合成或授权来源后重试。',
  SOURCE_RESOURCE_LIMIT: '检查本批日志规模和解析预算；先排查来源格式与积压，不要清空历史绕过上限。',
  SOURCE_INTERRUPTED: '服务已中断，确认 API 和存储恢复后，从上次已提交断点重试。',
  SOURCE_QUEUE_FULL: '等待分析队列释放后重试；本批次与断点未提交。',
  RULE_LIMIT_EXCEEDED: '请管理员减少该主机启用的规则数量，再重试采集。',
  ENGINE_VERSION_UNAVAILABLE: '核对 API 发布版本与规则语义版本，恢复兼容版本后再重试。',
}

export function SourceRecovery({ failure }: { failure: Source['last_error'] }) {
  if (!failure) return null
  return <div className="stage-note" aria-label="采集失败与恢复建议">
    <p className="error-message">{failure.message}</p>
    <p><strong>建议处理：</strong>{guidance[failure.code] ?? '保留此次执行记录，联系管理员按错误码和阶段核对；不要反复提交或修改断点。'}</p>
    <small>错误码：<code>{failure.code}</code> · 阶段：{failure.phase}</small>
  </div>
}
