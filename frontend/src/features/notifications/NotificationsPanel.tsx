import { Alert, Button, Empty, Input, Select } from 'antd'
import { FilterSelect } from '../../shared/ui/FilterSelect'
import { useState, type FormEvent } from 'react'
import { errorMessage, filterParams, formatTime, useAPI, type Page } from '../../shared/api/business'
import type { Session } from '../../shared/api/session'
import { Pagination, QueryState } from '../../shared/ui/QueryState'
import type { DatasetNavigation } from '../datasets/DatasetsPanel'
import { ConfigPanel } from './ConfigPanel'
import { DeliveryStatus } from './DeliverySummary'
import { deliveryCommand, deliveryPath, isActive, settingsPath, statusNames, type Config, type Delivery } from './delivery'

interface Attempt {
  attempt_no: number
  started_at_us: number
  finished_at_us: number | null
  error_code?: string
}

function Attempts({ item }: { item: Delivery }) {
  const [offset, setOffset] = useState(0)
  const query = useAPI<Page<Attempt>>(`${deliveryPath}/${item.id}/attempts?limit=10&offset=${offset}`)
  const page = query.data
  return <>
    <QueryState {...query} retry={query.reload} />
    {page && <>
      {page.items.length === 0 ? <Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description={<>尚未开始投递。</>} /> : <ol className="action-history">
        {page.items.map(attempt => <li key={attempt.attempt_no}>
          第 {attempt.attempt_no} 次 · {formatTime(attempt.started_at_us)} · {attempt.finished_at_us === null
            ? '发送中' : <>{attempt.error_code || '已发送'} · 结束于 {formatTime(attempt.finished_at_us)}</>}
        </li>)}
      </ol>}
      {(page.has_more || page.offset > 0) && <Pagination offset={page.offset} count={page.items.length} pageSize={page.limit} hasMore={page.has_more} onPage={setOffset} />}
    </>}
  </>
}

function Retry({ item, csrf, onQueued }: { item: Delivery; csrf: string; onQueued: (result: Delivery) => void }) {
  const [reason, setReason] = useState<string>()
  const [command] = useState(deliveryCommand)
  const [error, setError] = useState('')
  const [pending, setPending] = useState(false)
  async function retry(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (!reason) return
    setPending(true)
    setError('')
    try {
      onQueued(await command(`${deliveryPath}/${item.id}/retry`, { row_version: item.row_version, reason }, csrf))
    } catch (failure) {
      setError(errorMessage(failure))
    } finally { setPending(false) }
  }

  return <form className="filter-form" method="post" onSubmit={retry}>
    <div className="field">
      <label htmlFor={`reason-${item.id}`}>重投原因</label>
      <Select id={`reason-${item.id}`} value={reason} onChange={setReason} disabled={pending} placeholder="请选择核对结果" options={[
        { value: 'remote_recovered', label: '远端恢复' },
        { value: 'configuration_verified', label: '配置已核对' },
        { value: 'operator_recheck', label: '人工复核' },
      ]} />
      <small>将使用原配置 v{item.config_revision} 重新发送，远端可能收到重复消息。</small>
    </div>
    <Button htmlType="submit" type="primary" disabled={pending || !reason}>{pending ? '正在提交…' : '确认重投'}</Button>
    {error && <p role="alert" className="error-message">{error} 可刷新记录核对状态。</p>}
  </form>
}

function History({ item }: { item: Delivery }) {
  const [open, setOpen] = useState(false)
  return <details onToggle={event => setOpen(event.currentTarget.open)}>
    <summary>查看尝试历史（{item.attempts}）</summary>
    {open && <Attempts key={item.row_version} item={item} />}
  </details>
}

export function NotificationsPanel({ session, search, onNavigate, go }: DatasetNavigation & { session: Session; search: string }) {
  const manager = session.permissions.includes('notifications.manage')
  const config = useAPI<Config>('/notifications/config', { enabled: manager })
  const [notice, setNotice] = useState('')
  const params = new URLSearchParams(search)
  if (!params.has('limit')) params.set('limit', '10')
  const query = useAPI<Page<Delivery>>(`${deliveryPath}?${params}`, { pollWhen: page => page.items.some(isActive) })
  const page = query.data
  function queued(item: Delivery) {
    setNotice(`已受理投递 ${item.id}，提交时状态为“${statusNames[item.status]}”。请在全部记录中核对最终结果。`)
    query.reload()
  }
  function refresh() {
    setNotice('')
    query.reload()
  }
  return <>
    <p className="page-description">飞书通知失败不影响站内告警和处置。</p>
    {manager ? <QueryState {...config} retry={config.reload} /> : <p>当前为只读访问。请联系管理员核对配置或重投。</p>}
    {manager && config.data && <ConfigPanel key={config.data.revision} config={config.data} csrf={session.csrf_token} reload={config.reload}
      onSaved={saved => { setNotice(`已保存配置 v${saved.revision}。`); config.reload(); query.reload() }} onQueued={queued} />}
    {notice && <Alert showIcon type="info" title={notice} />}
    <search><form key={search} className="filter-form" action={settingsPath} method="get" aria-label="筛选投递记录" onSubmit={event => {
      event.preventDefault()
      go(`${settingsPath}?${filterParams(event.currentTarget)}`)
    }}>
      <div className="field">
        <label htmlFor="delivery-status">投递状态</label>
        <FilterSelect id="delivery-status" name="status" defaultValue={params.get('status') ?? ''}
          options={[{ value: '', label: '全部状态' }, ...Object.entries(statusNames).map(([value, label]) => ({ value, label }))]} />
      </div>
      <div className="field">
        <label htmlFor="delivery-alert">告警 ID</label>
        <Input id="delivery-alert" name="alert_id" maxLength={128} defaultValue={params.get('alert_id') ?? ''} />
      </div>
      <Button htmlType="submit" type="primary">筛选记录</Button>
      <Button htmlType="reset" onClick={() => go(settingsPath)}>清除筛选</Button>
    </form></search>
    <section className="panel notification-panel" aria-labelledby="deliveries-heading">
      <div className="section-heading">
        <h2 id="deliveries-heading">投递记录</h2>
        <Button disabled={query.loading} onClick={refresh}>刷新记录</Button>
      </div>
      <QueryState loading={query.loading && !page} error={query.error} retry={query.reload} />
      {page && <>
        {page.items.length === 0 ? <Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description={<>暂无符合条件的投递记录。请核对筛选条件及通知启用时间。</>} />
          : <ul className="delivery-list">{page.items.map(item => {
            const target = `/alerts/${item.alert_id}?back=${encodeURIComponent(settingsPath + (search ? '?' + search : ''))}`
            return <li key={item.id}>
              <div className="overview-row">
                {item.alert_id ? <a href={target} onClick={event => onNavigate(event, target)}>告警 {item.alert_id}</a> : <strong>测试消息</strong>}
                <DeliveryStatus item={item} />
              </div>
              <div className="muted">投递 {item.id} · 配置 v{item.config_revision} · 本轮 {item.cycle_attempts} 次 · 更新于 {formatTime(item.updated_at_us)}</div>
              <History item={item} />
              {manager && item.status === 'dead' && (config.data?.key_available && config.data.enabled
                ? <Retry key={item.row_version} item={item} csrf={session.csrf_token} onQueued={queued} />
                : <p>请先确认密钥可用并启用飞书通知，再重投。</p>)}
            </li>
          })}</ul>}
        <Pagination offset={page.offset} count={page.items.length} pageSize={page.limit} hasMore={page.has_more} onPage={offset => {
          params.set('offset', String(offset))
          go(`${settingsPath}?${params}`)
        }} />
      </>}
    </section>
  </>
}
