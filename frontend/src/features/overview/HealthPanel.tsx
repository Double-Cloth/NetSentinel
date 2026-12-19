import { RefreshButton } from '../../shared/ui/QueryState'
import { Alert } from 'antd'
import { Icon } from '../../shared/ui/Icon'
import { useAPI } from '../../shared/api/business'
import { fetchHealth, type Health } from '../../shared/api/client'

const checks = [
  ['api', 'API 服务', 'server'],
  ['database', 'SQLite 存储', 'database'],
  ['directory', '运行目录', 'folder'],
] as const

export function HealthPanel() {
  const { data: health, loading, error, reload } = useAPI<Health>('/health/ready', { load: fetchHealth, pollWhen: () => true })

  return (
    <section className="health-panel" aria-labelledby="health-heading" aria-busy={loading}>
      <div className="section-heading">
        <h2 id="health-heading">服务状态</h2>
        <RefreshButton onClick={reload} loading={loading}>重新检查</RefreshButton>
      </div>
      <div aria-live="polite">
        {error ? <Alert showIcon type="error" title={error} /> : null}
        <dl className="health-list">
          {checks.map(([key, label, icon]) => {
            let status = '等待检查'
            if (loading) status = '检查中…'
            else if (health) status = health.checks[key] === 'ready' ? '就绪' : '不可用'
            else if (error) status = '连接失败'
            return <div key={key}><dt><Icon name={icon} />{label}</dt><dd className="state" data-tone={health?.checks[key] === 'ready' ? 'success' : loading ? undefined : 'danger'}>{status}</dd></div>
          })}
        </dl>
        {health?.status === 'unavailable' ? <p className="error-message">部分检查未通过，请检查后端运行环境后重试。</p> : null}
      </div>
    </section>
  )
}
