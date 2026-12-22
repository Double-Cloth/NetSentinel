import { withSearch, type Navigation } from './navigation'
import { Button, Input, Modal, Select, type SelectProps } from 'antd'
import { useId, useState, type ReactNode } from 'react'
import { datetimeValue, filterParams, filterTime, localTimeCandidates, originalTimeCandidate, timeOffsetLabel } from '../api/business'
import { Icon } from './Icon'

const viewKeys = new Set(['limit', 'offset', 'view', 'line', 'back', 'draft_offset', 'attempt', 'compare'])

function FilterPanel({ params, children, summary }: { params: URLSearchParams; children: ReactNode; summary: ReactNode }) {
  const [open, setOpen] = useState(false)
  const count = Array.from(params).filter(([key, value]) => !viewKeys.has(key) && value).length
  const close = () => setOpen(false)
  return <search>
    <div className="filter-toolbar">
      <Button className="filter-toggle" aria-haspopup="dialog" aria-expanded={open} onClick={() => setOpen(true)}>
        <Icon name="filter" size={16} />筛选条件{count > 0 && ` · 已应用 ${count} 项`}
      </Button>
      {summary}
    </div>
    <Modal centered open={open} title="筛选条件" footer={null} width={680} getContainer=".ant-app" destroyOnHidden onCancel={close}>
      <div className="filter-dialog" onSubmit={close} onReset={close}>{children}</div>
    </Modal>
  </search>
}

type Field = { advanced?: boolean; name: string; label: string; options?: Record<string, string>; placeholder?: string }

// URL 筛选由 FormData 单次读取，清空和回填时由 FilterForm 重建字段。
function FilterSelect({ name, defaultValue, ...props }: SelectProps<string> & { name: string }) {
  const [value, setValue] = useState(defaultValue ?? '')
  return <>
    <Select {...props} value={value} onChange={setValue} />
    <input type="hidden" name={name} value={value} />
  </>
}

export const sourceField = { name: 'source', label: '日志来源', options: { ssh: 'SSH', nginx: 'Nginx' } }
export const datasetField = { advanced: true, name: 'dataset_id', label: '数据集 ID' }

type FilterFormProps = Pick<Navigation, 'go'> & {
  path: string; params: URLSearchParams; label: string; view?: string; button?: string
  fields?: Field[]
  time?: boolean
  inline?: boolean
  extra?: ReactNode
  adjust?: (params: URLSearchParams, action: string) => void
}

export function FilterForm({ path, params, label, fields = [], time, inline, view, button, extra, adjust, go }: FilterFormProps) {
  const [reset, setReset] = useState(0)
  const [validation, setValidation] = useState('')
  function apply(next: URLSearchParams) {
    if (view) next.set('view', view)
    go(withSearch(path, next))
  }
  const prefix = useId()
  function field({ name, label, options, placeholder }: Field) {
    const id = prefix + '-' + name
    const value = params.get(name) ?? ''
    return <div className="field" key={name}>
      <label htmlFor={id}>{label}</label>
      {options ? <FilterSelect id={id} name={name} defaultValue={value}
        options={[{ value: '', label: placeholder ?? '全部' }, ...Object.entries(options).map(([value, label]) => ({ value, label }))]} />
        : <Input type="search" id={id} name={name} placeholder={placeholder} defaultValue={value} spellCheck={false} />}
    </div>
  }
  const inputs = fields.filter(item => !item.advanced).map(field)
  const advanced = fields.filter(item => item.advanced)
  const form = (
    <form key={params.toString() + ':' + reset} className="filter-form" method="get" action={path} aria-label={label}
      onChange={() => setValidation('')}
      onReset={event => {
        event.preventDefault()
        setValidation('')
        setReset(value => value + 1)
        apply(new URLSearchParams())
      }}
      onSubmit={event => {
        event.preventDefault()
        let next: URLSearchParams
        try {
          next = filterParams(event.currentTarget, params)
          setValidation('')
        } catch (error) {
          event.stopPropagation()
          setValidation(error instanceof Error ? error.message : '请核对筛选时间。')
          return
        }
        const limit = params.get('limit')
        if (limit) next.set('limit', limit)
        const trigger = (event.nativeEvent as SubmitEvent).submitter
        adjust?.(next, trigger instanceof HTMLButtonElement ? trigger.value : '')
        apply(next)
      }}>
      {fields.length > 3 || (time && fields.length > 0) ? <div className="filter-fields">{inputs}</div> : inputs}
      {!!advanced.length && <details className="advanced-filters" open={advanced.some(item => params.has(item.name))}>
        <summary>按编号筛选</summary>
        <div className="filter-fields">{advanced.map(field)}</div>
      </details>}
      {time && <TimeRange prefix={prefix} params={params} />}
      {validation && <p role="alert" className="error-message filter-validation">{validation}</p>}
      <div className="filter-actions">
        <Button htmlType="reset" type="text">清除筛选</Button>
        <Button htmlType="submit" color="primary" variant="outlined" icon={<Icon name="search" size={16} />}>{button ?? label}</Button>
        {extra}
      </div>
    </form>
  )
  if (inline) return form
  const conditions = [...fields, ...(time ? [{ name: 'from_us', label: '从' }, { name: 'to_us', label: '到' }] : [])]
  const summary = conditions.map(({ name, label, options }: Field) => {
    const value = params.get(name)
    if (!value) return null
    const timeText = name.endsWith('_us') ? datetimeValue(value) : ''
    const repeated = timeText && localTimeCandidates(timeText).length > 1
    const text = name.endsWith('_us') ? filterTime(value) + ' 本地时间' + (repeated ? ' ' + timeOffsetLabel(value) : '')
      : options && Object.hasOwn(options, value) ? options[value] : value
    const caption = label + ' ' + text
    return <Button key={name} type="text" className="filter-chip" title={caption} aria-label={'移除筛选 ' + caption}
      onClick={event => {
        const next = new URLSearchParams(params)
        next.delete(name); next.delete('offset'); next.delete('line')
        event.currentTarget.closest('search')?.querySelector<HTMLButtonElement>('.filter-toggle')?.focus()
        apply(next)
      }}>
      <span>{caption}</span><Icon name="close" size={14} />
    </Button>
  })
  return <FilterPanel params={params} summary={summary}>{form}</FilterPanel>
}

function TimeField({ id, name, label, original }: { id: string; name: string; label: string; original: string | null }) {
  const [value, setValue] = useState(() => datetimeValue(original))
  const candidates = localTimeCandidates(value)
  const [occurrence, setOccurrence] = useState(() => originalTimeCandidate(candidates, original))
  const invalid = !!value && candidates.length === 0
  const ambiguous = candidates.length > 1
  return <div className="field field-time">
    <label htmlFor={id}>{label}（本地时间）</label>
    <Input id={id} name={name} type="datetime-local" step="1" value={value}
      aria-invalid={invalid} aria-describedby={invalid ? id + '-invalid' : undefined}
      onChange={event => {
        const next = event.target.value
        setValue(next)
        setOccurrence(originalTimeCandidate(localTimeCandidates(next), original))
      }} />
    {invalid && <small role="alert" id={id + '-invalid'} className="error-message">该本地时间不存在或无效，请重新选择。</small>}
    {ambiguous && <>
      <label htmlFor={id + '-occurrence'}>{label}的 UTC 偏移（本地时间出现两次）</label>
      <Select id={id + '-occurrence'} value={occurrence} placeholder="请选择 UTC 偏移"
        options={candidates.map((candidate, index) => ({ value: candidate, label: timeOffsetLabel(candidate) + '（第 ' + (index + 1) + ' 次）' }))}
        onChange={setOccurrence} />
      <input type="hidden" name={name + '_occurrence'} value={occurrence ?? ''} />
    </>}
  </div>
}

function TimeRange({ prefix, params }: { prefix: string; params: URLSearchParams }) {
  return <>
    <TimeField id={prefix + '-from'} name="from_us" label="起始时间" original={params.get('from_us')} />
    <TimeField id={prefix + '-to'} name="to_us" label="结束时间" original={params.get('to_us')} />
  </>
}
