import { decodeExactJSON } from '../../shared/api/client'
import { Alert, Button, Empty, Radio, Select, Table } from 'antd'
import { useEffect, useRef, useState, type FormEvent } from 'react'
import { errorMessage, formatTime, jsonRequest, requestAPI, useAPI, type Page } from '../../shared/api/business'
import type { Session } from '../../shared/api/session'
import { PageControls, QueryState } from '../../shared/ui/QueryState'
import { column } from '../../shared/ui/column'
import type { Dataset } from '../datasets/types'
import type { Navigation } from '../../shared/ui/navigation'
import { buildTaskRequest, ruleCatalogOptions, ruleCatalogPath, type RuleCatalogScope, type RuleSelection, type RuleSelectionMode } from './taskRequest'
import type { PublishedRule, Task } from './types'

export function CreateTask({ session, datasetID, go, close }: { close?: () => void; session: Session; datasetID: string; go: Navigation['go'] }) {
  const [search, setSearch] = useState('')
  const [query, setQuery] = useState('')
  useEffect(() => {
    const timer = window.setTimeout(() => setQuery(search.trim()), 250)
    return () => window.clearTimeout(timer)
  }, [search])
  const datasets = useAPI<Page<Dataset>>('/datasets?limit=100&status=ready&q=' + encodeURIComponent(query))
  const initialDataset = useRef(datasetID)
  const [value, setValue] = useState(datasetID)
  const input = useAPI<Dataset>('/datasets/' + encodeURIComponent(value), { enabled: !!value })
  const options = datasets.data?.items.map(dataset => ({
    value: dataset.id, label: [dataset.display_name, dataset.source_host, formatTime(dataset.created_at_us)].filter(Boolean).join(' · '),
  })) ?? []
  if (!query && input.data && !options.some(item => item.value === value)) {
    options.unshift({ value, label: [input.data.source_host, formatTime(input.data.created_at_us)].join(' · ') })
  }
  const [mode, setMode] = useState<RuleSelectionMode>('default')
  const [selection, setSelection] = useState<RuleSelection[]>([])
  const [pending, setPending] = useState(false)
  const [error, setError] = useState('')
  const key = useRef<{ body: string; key: string } | null>(null)
  const ready = input.data && !input.error && !input.loading && input.data.status === 'ready' && !input.data.deleted && input.data.valid_lines > 0

  function changeDataset(next: string) {
    setValue(next); setSelection([]); setError('')
  }

  function changeSelection(next: RuleSelection[]) {
    setSelection(next); setError('')
  }

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (pending || !ready || !input.data) return
    let payload: ReturnType<typeof buildTaskRequest>
    try { payload = buildTaskRequest(input.data, mode, selection) }
    catch (failure) { setError(failure instanceof Error ? failure.message : '请核对所选规则。'); return }
    const body = JSON.stringify(payload)
    if (key.current?.body !== body) key.current = { body, key: crypto.randomUUID() }
    setPending(true); setError('')
    try {
      const task = await requestAPI<Task>('/tasks', jsonRequest('POST', payload, key.current.key), session.csrf_token)
      key.current = null; go(`/tasks/${task.id}`)
    } catch (failure) { setError(errorMessage(failure)) } finally { setPending(false) }
  }

  return <>
    <p>选择要重新检查的日志。可以使用该主机的规则，也可以为这一次复核指定版本。</p>
    <form data-unsaved={value !== initialDataset.current || mode !== 'default' || !!selection.length} className="business-form" method="post" aria-label="手动复核" aria-busy={pending} onSubmit={submit}>
      <div className="field">
        <label htmlFor="analysis-dataset">数据集（必填）</label>
        <Select id="analysis-dataset" value={value || undefined} onChange={changeDataset} disabled={pending}
          placeholder="按主机、名称或数据集 ID 查找"
          showSearch={{ filterOption: false, onSearch: setSearch }} onOpenChange={open => { if (!open) setSearch('') }}
          loading={datasets.loading} options={options}
          notFoundContent={datasets.loading ? '正在查找…' : '没有可复核的数据集'} />
        {datasets.data?.has_more && <small>仅显示最近 100 条，请输入主机名、名称或编号缩小范围。</small>}
      </div>
      <QueryState {...datasets} />
      {!!value.trim() && <QueryState {...input} />}
      {input.data && <p role="status">{input.data.source_host} · {input.data.format.split('_')[0].toUpperCase()} · {input.data.valid_lines} 条有效事件</p>}
      {input.data && !input.loading && !ready && <Alert type="warning" showIcon title="该数据集尚未就绪或已删除，请选择其他数据集。" />}
      <div className="field">
        <span id="task-rule-mode-label">规则选择方式</span>
        <Radio.Group aria-labelledby="task-rule-mode-label" value={mode} disabled={pending} onChange={event => {
          setMode(event.target.value); setError('')
        }} options={[{ value: 'default', label: '当前启用规则' }, { value: 'explicit', label: '指定规则版本' }]} />
      </div>
      {mode === 'default' ? <p>按这台主机的设置，使用适合该日志格式的最新规则。</p> : <>
        <p>每条规则选一个版本，最多选 100 条。也可以临时使用已停用或已删除规则的历史发布版本。切换数据集后需重新选择。</p>
        {ready && input.data ? <TaskRulePicker key={input.data.id} source={input.data.format.split('_')[0]} selection={selection}
          disabled={pending} onChange={changeSelection} /> : <p>请先选择并读取就绪数据集，再指定规则版本。</p>}
      </>}
      <div className="form-actions">
        <Button onClick={close} disabled={pending}>取消</Button>
        <Button htmlType="submit" type="primary" loading={pending} disabled={!ready || (mode === 'explicit' && !selection.length)}>
          {pending ? '正在排队…' : '创建复核任务'}
        </Button>
      </div>
      {error && <Alert type="error" showIcon title={error} />}
    </form>
  </>
}

function TaskRulePicker({ source, selection, disabled, onChange }: {
  source: string; selection: RuleSelection[]; disabled: boolean; onChange: (next: RuleSelection[]) => void
}) {
  const [catalog, setCatalog] = useState<RuleCatalogScope>('current')
  const rules = useAPI<PublishedRule[]>(ruleCatalogPath(catalog), { decode: decodeExactJSON })
  const [ruleID, setRuleID] = useState('')
  const [offset, setOffset] = useState(0)
  const [version, setVersion] = useState<number>()
  const versions = useAPI<Page<PublishedRule>>('/rules/' + encodeURIComponent(ruleID) + '/versions?limit=25&offset=' + offset,
    { enabled: !!ruleID, decode: decodeExactJSON })
  const compatible = versions.data?.items.filter(entry => entry.source === source) ?? []
  const chosen = compatible.find(entry => entry.snapshot.version === version)
  const replacing = selection.some(entry => entry.rule_id === ruleID)
  const inCatalog = !!rules.data?.some(entry => entry.rule_id === ruleID)

  function changeCatalog(next: RuleCatalogScope) {
    if (next === catalog) return
    setCatalog(next); setRuleID(''); setOffset(0); setVersion(undefined)
  }

  return <div className="task-rule-picker">
    <div className="field">
      <span id="task-rule-catalog-label">规则范围</span>
      <Radio.Group aria-labelledby="task-rule-catalog-label" value={catalog} disabled={disabled}
        onChange={event => changeCatalog(event.target.value)}
        options={[{ value: 'current', label: '当前规则' }, { value: 'deleted', label: '已删除规则' }]} />
      {catalog === 'deleted' && <small>仅用于本次指定版本复核，已删除规则仍保持停用。</small>}
    </div>
    <div className="field">
      <label htmlFor="task-rule-id">已发布规则</label>
      <Select id="task-rule-id" value={ruleID || undefined} disabled={disabled || rules.loading || !!rules.error} placeholder="选择要复核的规则"
        showSearch={{ optionFilterProp: 'label' }} onChange={next => { setRuleID(next); setOffset(0); setVersion(undefined) }}
        options={ruleCatalogOptions(rules.data, catalog)} />
    </div>
    <QueryState {...rules} />
    {rules.data?.length === 0 && <Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description={catalog === 'deleted' ? '暂无已删除规则的历史版本。' : '暂无当前已发布规则。可以切换至已删除规则或请管理员发布规则。'} />}
    {ruleID && <>
      {rules.data && !inCatalog && <Alert type="warning" showIcon title="该规则已移出当前范围，请切换范围后重新选择。" />}
      <div className="field">
        <label htmlFor="task-rule-version">发布版本（仅显示 {source.toUpperCase()} 兼容版本）</label>
        <Select id="task-rule-version" value={version} disabled={disabled || !inCatalog || rules.loading || !!rules.error || versions.loading || !!versions.error} placeholder="选择固定的发布版本"
          onChange={setVersion} options={compatible.map(entry => ({ value: entry.snapshot.version, label: `v${entry.snapshot.version} · ${entry.name}` }))} />
      </div>
      <QueryState {...versions} />
      {versions.data && !compatible.length && <p role="status">本页没有兼容版本，可翻页查找更早版本或选择其他规则。</p>}
      {versions.data && <PageControls page={versions.data} onPage={next => { if (!disabled) { setOffset(next); setVersion(undefined) } }} />}
      <Button htmlType="button" disabled={disabled || !inCatalog || rules.loading || !!rules.error || versions.loading || !!versions.error || !chosen || (!replacing && selection.length >= 100)} onClick={() => {
        if (!chosen) return
        onChange([...selection.filter(entry => entry.rule_id !== chosen.rule_id), {
          rule_id: chosen.rule_id, name: chosen.name, source: chosen.source, version: chosen.snapshot.version, catalog,
        }])
      }}>{replacing ? '替换该规则版本' : '加入所选规则'}</Button>
    </>}
    <p id="selected-task-rules" role="status">已指定 {selection.length} 条规则</p>
    {!!selection.length && <div className="table-scroll" role="region" aria-labelledby="selected-task-rules" tabIndex={0}>
      <Table className="data-table responsive-table" pagination={false} rowKey="rule_id" dataSource={selection} columns={[
        { ...column('规则'), rowScope: 'row', render: (_, entry) => <>{entry.rule_id} · {entry.name}{entry.catalog === 'deleted' && <small> · 选自已删除规则</small>}</> },
        { ...column('固定版本'), render: (_, entry) => `v${entry.version}` },
        { ...column('操作'), render: (_, entry) => <Button type="link" danger htmlType="button" disabled={disabled}
          aria-label={'移除 ' + entry.rule_id} onClick={() => onChange(selection.filter(item => item.rule_id !== entry.rule_id))}>移除</Button> },
      ]} />
    </div>}
  </div>
}
