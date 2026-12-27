import { Button, Checkbox } from 'antd'
import { useState } from 'react'
import type { Navigation } from '../../shared/ui/navigation'
import { Icon } from '../../shared/ui/Icon'
import { actionLabels, batchSummary, linkTo, type AlertBatch, type Exchange } from './conversation'

interface Props {
  entry: Exchange
  batch: AlertBatch
  writing: boolean
  enabled: boolean
  onNavigate: Navigation['onNavigate']
  onSubmit: (selected: string[]) => void
  onCancel: () => void
}

export function AlertBatchCard({ entry, batch, writing, enabled, onNavigate, onSubmit, onCancel }: Props) {
  const [selected, setSelected] = useState<string[]>([])
  const { results, outcome } = entry
  const ids = batch.targets.map(row => row.id)
  const retry = results?.filter(result => result.state === 'retry').map(result => result.id)
  const pending = retry ?? selected
  const label = actionLabels[batch.action]
  const choosing = !results && !outcome
  const all = selected.length === ids.length
  return <section className="agent-batch" aria-label={outcome ? '批量操作记录' : '待确认批量操作'}>
    <strong>批量{label}{results && ' · 提交前快照'}</strong>
    {batch.reason && <div className="agent-text">共同理由 · {batch.reason}</div>}
    {choosing && <div className="agent-batch-all">
      <Checkbox disabled={writing || !enabled} checked={all} indeterminate={!all && selected.length > 0}
        onChange={event => setSelected(event.target.checked ? ids : [])}>全选可操作项</Checkbox>
      <span role="status">已选 {selected.length} / {ids.length}</span>
    </div>}
    {entry.items?.map(item => {
      const result = results?.find(row => row.id === item.id)
      const eligible = ids.includes(item.id)
      return <div className="agent-batch-row" key={item.id}>
        {choosing && eligible && <Checkbox aria-label={'选择告警 ' + item.id} disabled={writing || !enabled}
          checked={selected.includes(item.id)} onChange={event => setSelected(event.target.checked
            ? [...selected, item.id] : selected.filter(id => id !== item.id))} />}
        <a className="agent-link" href={linkTo(item)} onClick={event => onNavigate(event, linkTo(item))}>
          <span><strong><code>{item.id}</code></strong>{item.label}
            {result && <span className="agent-batch-result" data-state={result.state}>{result.text}</span>}
            {results && eligible && !result && <span className="agent-batch-result">未勾选</span>}
          </span><Icon name="right" size={15} />
        </a>
      </div>
    })}
    {!outcome && <>
      {results && <div role="alert">{batchSummary(results)}请先核对详情，重试将复用原请求。</div>}
      {!enabled && <span role="alert">当前无法确认，请重新查询并核对权限。</span>}
      <div className="actions">
        <Button disabled={writing} onClick={onCancel}>{results ? '停止重试' : '取消'}</Button>
        <Button type="primary" loading={writing} danger={['close', 'false_positive'].includes(batch.action)}
          disabled={!enabled || !pending.length} onClick={() => onSubmit(pending)}>
          {results ? '仅重试待核对项' : '确认' + label}（{pending.length}）
        </Button>
      </div>
    </>}
  </section>
}
