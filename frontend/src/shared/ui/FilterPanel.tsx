import { withSearch, type Navigation } from './navigation'
import { Button, Input } from 'antd'
import { useId, useRef, useState, type ReactNode } from 'react'
import { datetimeValue, filterParams } from '../api/business'
import { FilterSelect } from './FilterSelect'
import { Icon } from './Icon'

const viewKeys = new Set(['limit', 'offset', 'view', 'line', 'back', 'draft_offset', 'attempt', 'compare'])

export function appliedCount(params: URLSearchParams) {
  return Array.from(params).filter(([key, value]) => !viewKeys.has(key) && value).length
}

export function FilterPanel({ params, children }: { params: URLSearchParams; children: ReactNode }) {
  const [open, setOpen] = useState(false)
  const id = useId()
  const toggle = useRef<HTMLButtonElement>(null)
  const count = appliedCount(params)
  function collapse() {
    if (!open || !toggle.current?.offsetWidth) return
    setOpen(false)
    toggle.current.focus()
    toggle.current.scrollIntoView({ block: 'nearest' })
  }
  return <search onSubmit={collapse} onReset={collapse} onKeyDown={event => {
    if (event.defaultPrevented || event.key !== 'Escape' || !open || !toggle.current?.offsetWidth) return
    event.stopPropagation()
    collapse()
  }}>
    <Button ref={toggle} className="filter-toggle" aria-controls={id} aria-expanded={open} onClick={() => setOpen(value => !value)}>
      筛选条件{count > 0 && ` · 已应用 ${count} 项`}<Icon name="down" />
    </Button>
    <div id={id}>{children}</div>
    {count > 0 && <small className="applied-count">已应用 {count} 项筛选条件</small>}
  </search>
}

type Field = { name: string; label: string; options?: Record<string, string>; placeholder?: string }

export const sourceField = { name: 'source', label: '日志来源', options: { ssh: 'SSH', nginx: 'Nginx' } }
export const datasetField = { name: 'dataset_id', label: '数据集 ID' }

type FilterFormProps = Pick<Navigation, 'go'> & {
  path: string; params: URLSearchParams; label: string; children?: ReactNode; view?: string; button?: string
  fields?: Field[]
  time?: boolean
  inline?: boolean
  extra?: ReactNode
  adjust?: (params: URLSearchParams, action: string) => void
}

export function FilterForm({ path, params, label, children, fields = [], time, inline, view, button, extra, adjust, go }: FilterFormProps) {
  const [reset, setReset] = useState(0)
  function apply(next: URLSearchParams) {
    if (view) next.set('view', view)
    go(withSearch(path, next))
  }
  const prefix = useId()
  const inputs = fields.map(({ name, label, options, placeholder }) => {
    const id = prefix + '-' + name
    const value = params.get(name) ?? ''
    return <div className="field" key={name}>
      <label htmlFor={id}>{label}</label>
      {options ? <FilterSelect id={id} name={name} defaultValue={value}
        options={[{ value: '', label: placeholder ?? '全部' }, ...Object.entries(options).map(([value, label]) => ({ value, label }))]} />
        : <Input type="search" id={id} name={name} placeholder={placeholder} defaultValue={value} spellCheck={false} />}
    </div>
  })
  const form = (
    <form key={params.toString() + ':' + reset} className="filter-form" method="get" action={path} aria-label={label}
      onReset={event => {
        event.preventDefault()
        setReset(value => value + 1)
        apply(new URLSearchParams())
      }}
      onSubmit={event => {
        event.preventDefault()
        const next = filterParams(event.currentTarget, params)
        const limit = params.get('limit')
        if (limit) next.set('limit', limit)
        const trigger = (event.nativeEvent as SubmitEvent).submitter
        adjust?.(next, trigger instanceof HTMLButtonElement ? trigger.value : '')
        apply(next)
      }}>
      {fields.length > 3 || (time && fields.length > 0) ? <div className="filter-fields">{inputs}</div> : inputs}
      {time && <TimeRange prefix={prefix} params={params} />}
      {children}
      <div className="filter-actions">
        <Button htmlType="reset" type="text">清除筛选</Button>
        <Button htmlType="submit" color="primary" variant="outlined" icon={<Icon name="search" size={16} />}>{button ?? label}</Button>
        {extra}
      </div>
    </form>
  )
  return inline ? form : <FilterPanel params={params}>{form}</FilterPanel>
}

export function TimeRange({ prefix, params }: { prefix: string; params: URLSearchParams }) {
  const from = datetimeValue(params.get('from_us'))
  const to = datetimeValue(params.get('to_us'))
  function checkOrder(input: HTMLInputElement) {
    const form = input.form
    const start = form?.elements.namedItem('from_us')
    const end = form?.elements.namedItem('to_us')
    if (start instanceof HTMLInputElement && end instanceof HTMLInputElement) end.min = start.value
  }
  return <>
    <div className="field field-time">
      <label htmlFor={prefix + '-from'}>起始时间（UTC）</label>
      <Input id={prefix + '-from'} name="from_us" type="datetime-local" step="1" defaultValue={from}
        onInput={event => checkOrder(event.currentTarget)} />
    </div>
    <div className="field field-time">
      <label htmlFor={prefix + '-to'}>结束时间（UTC）</label>
      <Input id={prefix + '-to'} name="to_us" type="datetime-local" step="1" defaultValue={to} min={from}
        onInput={event => checkOrder(event.currentTarget)} />
    </div>
  </>
}
