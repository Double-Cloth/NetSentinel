import { formatTime } from '../../shared/api/business'
import { formatGroup } from './FindingSummary'
import './alert-list.css'

export function AlertGroup({ values }: { values: unknown[] }) {
  const full = formatGroup(values)
  if (full.length <= 48) return <>{full}</>
  return <>
    <span className="alert-group-full">{full}</span>
    <details className="alert-group-compact">
      <summary>{full.slice(0, 36)}… · 展开完整分组</summary>
      <p>{full}</p>
    </details>
  </>
}

export function AlertTriggerTime({ value }: { value: Parameters<typeof formatTime>[0] }) {
  const full = formatTime(value)
  if (full === '—') return <>{full}</>
  const micros = BigInt(typeof value === 'number' ? value : value.rawJSON)
  const remainder = (micros % 1000n + 1000n) % 1000n
  const instant = new Date(Number((micros - remainder) / 1000n)).toISOString()
  return <time dateTime={instant} title={full}>
    <span className="alert-time-full">{full}</span>
    <span className="alert-time-compact">{full.slice(0, 19)}<small> 本地时间</small></span>
  </time>
}
