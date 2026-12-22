import type { Source } from './source'

export function SourceOnboarding({ source }: { source: Pick<Source, 'health' | 'enabled' | 'last_success_at_us'> }) {
  if (source.health === 'deleted') return null
  const next = source.health === 'pending' ? '下一步：配置 SFTP 连接或绑定部署者提供的授权条目。'
    : source.health === 'failed' ? '下一步：先核对失败记录和断点，再决定是否重试；重新测试连接不会推进断点。'
      : !source.enabled ? '下一步：测试连接并核对预览，确认主机名、格式和诊断后再启用采集。'
        : source.last_success_at_us === null ? '采集已启用，等待首次实际采集；启用不代表日志已成功入库。'
          : '采集计划已启用。请结合最近成功时间、批次和分析任务核对运行结果。'
  return <aside className="stage-note" aria-label="来源接入步骤">
    <strong>接入与验证</strong>
    <ol>
      <li>准备授权：由部署者开放目标范围，提供固定主机公钥和只读账号密钥。</li>
      <li>测试连接：读取预览并核对日志主机名、时间格式与异常行；测试不产生批次。</li>
      <li>启用采集：确认后开启计划，在采集批次和自动分析中查看真实结果。</li>
    </ol>
    <p role="status">{next}</p>
  </aside>
}
