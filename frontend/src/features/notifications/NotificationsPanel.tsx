import { DetailDialog } from '../../shared/ui/DetailDialog'
import { diagnostic } from '../../shared/api/diagnostics'
import { ResourceTable } from '../../shared/ui/ResourceTable'
import { column } from '../../shared/ui/column'
import { useConfirm } from '../../shared/ui/useConfirm'
import { FilterForm } from '../../shared/ui/FilterPanel'
import { Alert, Button, Empty, Select } from 'antd'
import { useState, type FormEvent } from 'react'
import { errorMessage, formatTime, useAPI, type Page } from '../../shared/api/business'
import type { Session } from '../../shared/api/session'
import { PageControls, QueryState, RefreshButton } from '../../shared/ui/QueryState'
import { pageURL, type Navigation } from '../../shared/ui/navigation'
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
    <QueryState {...query} />
    {page && <>
      {page.items.length === 0 ? <Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description={<>尚未开始投递。</>} /> : <ol className="action-history">
        {page.items.map(attempt => <li key={attempt.attempt_no}>
          第 {attempt.attempt_no} 次 · {formatTime(attempt.started_at_us)} · {attempt.finished_at_us === null
            ? '发送中' : <>{attempt.error_code ? diagnostic(attempt.error_code) : '已发送'} · 结束于 {formatTime(attempt.finished_at_us)}</>}
        </li>)}
      </ol>}
      {(page.has_more || page.offset > 0) && <PageControls page={page} onPage={setOffset} />}
    </>}
  </>
}

function Retry({ item, csrf, onQueued }: { item: Delivery; csrf: string; onQueued: (result: Delivery) => void }) {
  const confirm = useConfirm()
  const [reason, setReason] = useState<string>()
  const [command] = useState(deliveryCommand)
  const [error, setError] = useState('')
  const [pending, setPending] = useState(false)
  async function retry(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (pending || !reason || !await confirm('将按原配置重投，远端可能收到重复消息。', '确认重投')) return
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
  return <DetailDialog title={`查看尝试历史（${item.attempts}）`}>
    <Attempts key={item.row_version} item={item} />
  </DetailDialog>
}

export function NotificationsPanel({ session, search, onNavigate, go }: Navigation & { session: Session; search: string }) {
  const manager = session.permissions.includes('notifications.manage')
  const [editing, setEditing] = useState<Config>()
  const [reset, setReset] = useState(0)
  const config = useAPI<Config>('/notifications/config', { enabled: manager })
  const [notice, setNotice] = useState('')
  const [tracked, setTracked] = useState<Delivery>()
  const [savedConfig, setSavedConfig] = useState<Config>()
  const current = savedConfig && savedConfig.revision > (config.data?.revision ?? 0) ? savedConfig : config.data
  const params = new URLSearchParams(search)
  if (!params.has('limit')) params.set('limit', '10')
  const query = useAPI<Page<Delivery>>(`${deliveryPath}?${params}`, { pollWhen: page => page.items.some(isActive), refreshAfterPurge: true })
  const page = query.data
  const result = tracked && page?.items.find(item => item.id === tracked.id && item.row_version >= tracked.row_version)
  function queued(item: Delivery) {
    setNotice('')
    setTracked(item)
    query.reload()
  }
  function refresh() {
    setNotice('')
    query.reload()
  }
  return <>
    <p className="page-description">飞书通知失败不影响站内告警和处置。</p>
    {manager ? <QueryState {...config} /> : <p>当前为只读访问。请联系管理员核对配置或重投。</p>}
    {manager && current && <ConfigPanel key={reset + ':' + (editing?.revision ?? current.revision)} config={editing ?? current}
      changed={!!editing && editing.revision !== current.revision} onEdit={value => { setEditing(value); setNotice('') }}
      csrf={session.csrf_token} reload={() => { setEditing(undefined); setReset(value => value + 1); config.reload() }}
      onSaved={saved => { setEditing(undefined); setSavedConfig(saved); setTracked(undefined); setNotice(`已保存配置 v${saved.revision}。`); config.reload(); query.reload() }} onQueued={queued} />}
    {notice && <Alert showIcon type="success" title={notice} />}
    {tracked && <Alert showIcon type={result?.status === 'sent' ? 'success' : result?.status === 'dead' ? 'error' : 'info'}
      title={<>{tracked.alert_id ? '告警投递' : '测试消息'} · 配置 v{tracked.config_revision} · {result
        ? <DeliveryStatus item={result} /> : <>已受理 {tracked.id}，请在全部记录中核对最终结果。</>}</>}
      action={!result && search ? <Button onClick={() => go(settingsPath)}>查看全部记录</Button> : undefined} />}
    <section className="panel notification-panel" aria-labelledby="deliveries-heading">
      <div className="section-heading">
        <h2 id="deliveries-heading">投递记录</h2>
        <RefreshButton loading={query.loading} onClick={refresh}>刷新记录</RefreshButton>
      </div>
      <FilterForm path={settingsPath} params={params} go={go} label="筛选投递记录" button="筛选记录" fields={[
        { name: 'status', label: '投递状态', options: statusNames }, { name: 'alert_id', label: '告警 ID' },
      ]} />
      <QueryState {...query} />
      {page && <>
        {page.items.length === 0 ? <Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description={<>暂无符合条件的投递记录。请核对筛选条件及通知启用时间。</>} />
          : <ResourceTable key={search} label="投递记录" items={page.items} identify={item => item.id}
              columns={[
                { ...column('消息'), rowScope: 'row', render: (_, item) => {
                  const target = `/alerts/` + item.alert_id + '?back=' + encodeURIComponent(settingsPath + (search ? '?' + search : ''))
                  return item.alert_id ? <a href={target} onClick={event => onNavigate(event, target)}>告警 {item.alert_id}</a> : '测试消息'
                } },
                { ...column('投递状态'), render: (_, item) => <DeliveryStatus item={item} /> },
                { ...column('投递 / 配置'), render: (_, item) => <>{item.id}<br />配置 v{item.config_revision} · 本轮 {item.cycle_attempts} 次</> },
                { ...column('更新时间'), render: (_, item) => formatTime(item.updated_at_us) },
              ]}
              actions={item => <>
                <History item={item} />
                {session.permissions.includes('notifications.retry') && item.status === 'dead' && (config.data?.key_available && config.data.enabled
                  ? <Retry key={item.row_version} item={item} csrf={session.csrf_token} onQueued={queued} />
                  : <p>请先确认密钥可用并启用飞书通知，再重投。</p>)}
              </>} />}
        <PageControls page={page} onPage={offset => go(pageURL(settingsPath, params, offset))} />
      </>}
    </section>
  </>
}
