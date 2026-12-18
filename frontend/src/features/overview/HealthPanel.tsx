import { Alert, Button } from 'antd'
import { Icon } from '../../shared/ui/Icon'
import { useEffect, useState } from 'react'
import { fetchHealth, type Health } from '../../shared/api/client'

const checks = [
  ['api', 'API 服务', 'server'],
  ['database', 'SQLite 存储', 'database'],
  ['directory', '运行目录', 'folder'],
] as const

export function HealthPanel() {
  const [health, setHealth] = useState<Health | null>(null)
  const [error, setError] = useState('')
  const [loading, setLoading] = useState(true)
  const [attempt, setAttempt] = useState(0)

  useEffect(() => {
    const current = new AbortController()
    fetchHealth(current.signal).then(result => {
      if (!current.signal.aborted) setHealth(result)
    }).catch((cause: unknown) => {
      if (current.signal.aborted) return
      setError(cause instanceof Error ? cause.message : '无法连接服务，请确认后端已启动。')
    }).finally(() => {
      if (!current.signal.aborted) setLoading(false)
    })
    return () => current.abort()
  }, [attempt])

  function refresh() {
    setLoading(true)
    setError('')
    setHealth(null)
    setAttempt(value => value + 1)
  }

  return (
    <section className="health-panel" aria-labelledby="health-heading" aria-busy={loading}>
      <div className="section-heading">
        <h2 id="health-heading">服务状态</h2>
        <Button onClick={refresh} disabled={loading}>{loading ? '检查中…' : '重新检查'}<Icon name="refresh" size={15} /></Button>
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
