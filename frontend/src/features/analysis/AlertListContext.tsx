import { formatTime } from '../../shared/api/business'
import { formatGroup } from './FindingSummary'
import './alert-list.css'

export function AlertGroup({ values }: { values: unknown[] }) {
  const full = formatGroup(values)
  if (full.length <= 48) return <>{full}</>
  return <>
    <span className="alert-group-full">{full}</span>
    <details className="alert-group-compact">
      <summary aria-label="完整分组"><span className="alert-group-preview">{full}</span><span>详情</span></summary>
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
  const seconds = full.replace(/\.\d+ 本地时间$/, '')
  return <>
    <time className="alert-time-full" dateTime={instant}>{full}</time>
    <details className="alert-time-compact">
      <summary aria-label="查看完整触发时间"><span>{seconds}<small>本地时间</small></span></summary>
      <p><time dateTime={instant}>{full}</time></p>
    </details>
  </>
}
