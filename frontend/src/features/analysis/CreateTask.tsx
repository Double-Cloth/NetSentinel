import { decodeExactJSON } from '../../shared/api/client'
import { Alert, AutoComplete, Button, Empty, Radio, Select, Table } from 'antd'
import { useEffect, useRef, useState, type FormEvent } from 'react'
import { errorMessage, formatTime, jsonRequest, requestAPI, useAPI, type Page } from '../../shared/api/business'
import type { Session } from '../../shared/api/session'
import { PageControls, QueryState } from '../../shared/ui/QueryState'
import { column } from '../../shared/ui/column'
import type { Dataset } from '../datasets/types'
import type { Navigation } from '../../shared/ui/navigation'
import { buildTaskRequest, type RuleSelection, type RuleSelectionMode } from './taskRequest'
import type { PublishedRule, Task } from './types'

export function CreateTask({ session, datasetID, go }: { session: Session; datasetID: string; go: Navigation['go'] }) {
  const datasets = useAPI<Page<Dataset>>('/datasets?limit=100')
  // 只在进入页面时使用深链接预填。之后筛选任务列表不能覆盖正在编辑的复核表单。
  const initialDataset = useRef(datasetID)
  const [value, setValue] = useState(datasetID)
  const [lookup, setLookup] = useState(datasetID.trim())
  const selected = value.trim()
  useEffect(() => {
    if (selected === lookup) return
    const timer = window.setTimeout(() => setLookup(selected), 250)
    return () => window.clearTimeout(timer)
  }, [selected, lookup])
  const input = useAPI<Dataset>('/datasets/' + encodeURIComponent(lookup), { enabled: !!lookup && selected === lookup })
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

  return <section className="panel" aria-labelledby="create-task-heading">
    <h2 id="create-task-heading" tabIndex={-1}>手动复核</h2>
    <p>选择就绪数据集，使用当前启用规则，或指定已发布的历史版本。创建后规则快照固定。</p>
    <form data-unsaved={value !== initialDataset.current || mode !== 'default' || !!selection.length} className="business-form" method="post" aria-labelledby="create-task-heading" onSubmit={submit}>
      <div className="field">
        <label htmlFor="analysis-dataset">待分析数据集 ID（必填）</label>
        <AutoComplete id="analysis-dataset" value={value} onChange={changeDataset} disabled={pending}
          placeholder="输入数据集 ID，或选择就绪数据集"
          showSearch={{ filterOption: (text, option) => String(option?.label).toLowerCase().includes(text.toLowerCase()) }}
          options={datasets.data?.items.filter(dataset => dataset.status === 'ready' && !dataset.deleted).map(dataset => ({
            value: dataset.id, label: dataset.source_host + ' · ' + formatTime(dataset.created_at_us) + ' · ' + dataset.id,
          }))} />
      </div>
      <QueryState {...datasets} retry={datasets.reload} />
      {!!value.trim() && <QueryState {...input} retry={input.reload} />}
      {input.data && <p role="status">{input.data.source_host} · {input.data.format.split('_')[0].toUpperCase()} · {input.data.valid_lines} 条有效事件</p>}
      {input.data && !input.loading && !ready && <Alert type="warning" showIcon title="该数据集尚未就绪或已删除，请选择其他数据集。" />}
      <div className="field">
        <span id="task-rule-mode-label">规则选择方式</span>
        <Radio.Group aria-labelledby="task-rule-mode-label" value={mode} disabled={pending} onChange={event => {
          setMode(event.target.value); setError('')
        }} options={[{ value: 'default', label: '当前启用规则' }, { value: 'explicit', label: '指定规则版本' }]} />
      </div>
      {mode === 'default' ? <p>提交时由服务端选择与来源匹配、当前启用的最新发布版本。</p> : <>
        <p>每条规则可指定一个版本，最多 100 条；可复核已停用规则。切换数据集会清空所选版本。</p>
        {ready && input.data ? <TaskRulePicker key={input.data.id} source={input.data.format.split('_')[0]} selection={selection}
          disabled={pending} onChange={changeSelection} /> : <p>请先选择并读取就绪数据集，再指定规则版本。</p>}
      </>}
      <div className="form-actions">
        <a href="#tasks-heading">返回任务列表</a>
        <Button htmlType="submit" type="primary" loading={pending} disabled={!ready || (mode === 'explicit' && !selection.length)}>
          {pending ? '正在排队…' : '创建复核任务'}
        </Button>
      </div>
      {error && <Alert type="error" showIcon title={error} />}
    </form>
  </section>
}

function TaskRulePicker({ source, selection, disabled, onChange }: {
  source: string; selection: RuleSelection[]; disabled: boolean; onChange: (next: RuleSelection[]) => void
}) {
  const rules = useAPI<PublishedRule[]>('/rules')
  const [ruleID, setRuleID] = useState('')
  const [offset, setOffset] = useState(0)
  const [version, setVersion] = useState<number>()
  const versions = useAPI<Page<PublishedRule>>('/rules/' + encodeURIComponent(ruleID) + '/versions?limit=25&offset=' + offset,
    { enabled: !!ruleID, decode: decodeExactJSON })
  const compatible = versions.data?.items.filter(entry => entry.source === source) ?? []
  const chosen = compatible.find(entry => entry.snapshot.version === version)
  const replacing = selection.some(entry => entry.rule_id === ruleID)

  return <div className="task-rule-picker">
    <div className="field">
      <label htmlFor="task-rule-id">已发布规则</label>
      <Select id="task-rule-id" value={ruleID || undefined} disabled={disabled || rules.loading || !!rules.error} placeholder="选择要复核的规则"
        showSearch={{ optionFilterProp: 'label' }} onChange={next => { setRuleID(next); setOffset(0); setVersion(undefined) }}
        options={rules.data?.map(entry => ({ value: entry.rule_id, label: `${entry.rule_id} · ${entry.name}${entry.enabled ? '' : '（当前已停用）'}` }))} />
    </div>
    <QueryState {...rules} retry={rules.reload} />
    {rules.data?.length === 0 && <Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description="暂无已发布规则。请管理员先发布规则。" />}
    {ruleID && <>
      <div className="field">
        <label htmlFor="task-rule-version">发布版本（仅显示 {source.toUpperCase()} 兼容版本）</label>
        <Select id="task-rule-version" value={version} disabled={disabled || versions.loading || !!versions.error} placeholder="选择固定的发布版本"
          onChange={setVersion} options={compatible.map(entry => ({ value: entry.snapshot.version, label: `v${entry.snapshot.version} · ${entry.name}` }))} />
      </div>
      <QueryState {...versions} retry={versions.reload} />
      {versions.data && !compatible.length && <p role="status">本页没有兼容版本，可翻页查找更早版本或选择其他规则。</p>}
      {versions.data && <PageControls page={versions.data} onPage={next => { if (!disabled) { setOffset(next); setVersion(undefined) } }} />}
      <Button htmlType="button" disabled={disabled || versions.loading || !!versions.error || !chosen || (!replacing && selection.length >= 100)} onClick={() => {
        if (!chosen) return
        onChange([...selection.filter(entry => entry.rule_id !== chosen.rule_id), {
          rule_id: chosen.rule_id, name: chosen.name, source: chosen.source, version: chosen.snapshot.version,
        }])
      }}>{replacing ? '替换该规则版本' : '加入所选规则'}</Button>
    </>}
    <p id="selected-task-rules" role="status">已指定 {selection.length} 条规则</p>
    {!!selection.length && <div className="table-scroll" role="region" aria-labelledby="selected-task-rules" tabIndex={0}>
      <Table className="data-table responsive-table" pagination={false} rowKey="rule_id" dataSource={selection} columns={[
        { ...column('规则'), rowScope: 'row', render: (_, entry) => <>{entry.rule_id} · {entry.name}</> },
        { ...column('固定版本'), render: (_, entry) => `v${entry.version}` },
        { ...column('操作'), render: (_, entry) => <Button type="link" danger htmlType="button" disabled={disabled}
          aria-label={'移除 ' + entry.rule_id} onClick={() => onChange(selection.filter(item => item.rule_id !== entry.rule_id))}>移除</Button> },
      ]} />
    </div>}
  </div>
}
