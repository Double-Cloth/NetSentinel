import { Icon } from '../../shared/ui/Icon'
import { useAPI, formatTime, type Page } from '../../shared/api/business'
import { QueryState } from '../../shared/ui/QueryState'
import type { DatasetNavigation } from '../datasets/DatasetsPanel'
import { deliveryPath, settingsPath, isActive, statusNames, type Delivery } from './delivery'

type Links = Pick<DatasetNavigation, 'onNavigate'>

export function DeliveryStatus({ item }: { item: Delivery }) {
  return <span className={item.status === 'dead' ? 'error-message' : undefined}>
    {statusNames[item.status]} · 已尝试 {item.attempts} 次
    {item.error_code && <> · <code>{item.error_code}</code></>}
    {item.status === 'retry_wait' && item.next_at_us !== null && <> · 下次计划 {formatTime(item.next_at_us)}</>}
  </span>
}

export function AlertDelivery({ id, onNavigate }: Links & { id: string }) {
  const filter = '?alert_id=' + encodeURIComponent(id)
  const query = useAPI<Page<Delivery>>(deliveryPath + filter, { pollWhen: page => page.items.some(isActive) })
  const item = query.data?.items[0]
  const target = settingsPath + filter
  return <>
    <div className="overview-row">
      <strong>飞书通知</strong>
      <a href={target} onClick={event => onNavigate(event, target)}>查看投递记录</a>
    </div>
    <QueryState loading={query.loading && !query.data} error={query.error} retry={query.reload} />
    {query.data && <p role="status">{item ? <DeliveryStatus item={item} /> : '此告警没有投递记录。'}</p>}
  </>
}

function Attention({ status, onNavigate }: Links & { status: 'dead' | 'retry_wait' }) {
  const filter = '?status=' + status
  const target = settingsPath + filter
  const query = useAPI<Page<Delivery>>(deliveryPath + filter + '&limit=1', { pollWhen: () => true })
  const item = query.data?.items[0]
  return <div className="delivery-row">
    <a href={target} onClick={event => onNavigate(event, target)}>
      <Icon name={status === 'dead' ? 'error' : 'clock'} />{statusNames[status]}
    </a>
    <QueryState loading={query.loading && !query.data} error={query.error} retry={query.reload} />
    {query.data && <div role="status">{item
      ? <><span>{item.alert_id ? '告警通知' : '测试消息'} · </span><DeliveryStatus item={item} />{query.data.has_more && ' · 还有其他记录'}</>
      : <span className="muted">暂无记录</span>}</div>}
  </div>
}

export function DeliverySummary({ onNavigate }: Links) {
  return <section className="notification-panel" aria-labelledby="notify-summary">
    <div className="section-heading">
      <h2 id="notify-summary">飞书通知</h2>
      <a href={settingsPath} onClick={event => onNavigate(event, settingsPath)}>全部投递记录<Icon name="arrow" size={16} /></a>
    </div>
    <div>
      <Attention status="dead" onNavigate={onNavigate} />
      <Attention status="retry_wait" onNavigate={onNavigate} />
    </div>
  </section>
}
