import { reconcileNameEdit, type NameDraft, type NameRecord } from './nameEdit'
import { Icon } from './Icon'
import { Alert, App, Button, Checkbox, Dropdown, Input, Modal, Table, type TableColumnsType } from 'antd'
import { useEffect, useRef, useState, type ReactNode } from 'react'
import { ApiError } from '../api/client'
import { errorMessage, jsonRequest, requestAPI } from '../api/business'
import { column } from './column'
import { useConfirm } from './useConfirm'
import { retainPageSelection } from './pageSelection'

export interface RowCommand<T> {
  label: string
  impact: string
  danger?: boolean
  removes?: boolean
  group?: string
  available?: (item: T) => boolean
  run: (item: T, key: string) => Promise<unknown>
}

interface Props<T extends object> {
  label: string
  items: T[]
  columns: TableColumnsType<T>
  identify: (item: T) => string
  groupBy?: (item: T) => string
  groupMode?: 'host' | 'date'
  describe?: (item: T) => string
  actions?: (item: T) => ReactNode
  commands?: RowCommand<T>[]
  selectable?: boolean
  disabled?: boolean
  responsive?: boolean
  reload?: () => void
  onPageEmptied?: () => void
}

// 选择仅属于当前页，调用方以查询字符串为 key。轮询换页时不把选择转给新行。
export function ResourceTable<T extends object>({ label, items, identify, groupBy, groupMode = 'host', describe = identify, columns, actions,
  commands = [], selectable = true, disabled, responsive = true, reload, onPageEmptied }: Props<T>) {
  const [collapsed, setCollapsed] = useState(new Set<string>())
  const groups = new Map<string, T[]>()
  if (groupBy) for (const item of items) {
    const key = groupBy(item) || '未知主机'
    const rows = groups.get(key)
    if (rows) rows.push(item)
    else groups.set(key, [item])
  }
  const anyCollapsed = Array.from(groups.keys()).some(name => collapsed.has(name))
  const [selection, setSelection] = useState<string[]>([])
  const [pending, setPending] = useState('')
  const [failure, setFailure] = useState<{ label: string; summary: string; errors: Map<string, string> }>()
  const keys = useRef(new Map<string, string>())
  const confirm = useConfirm()
  const { message } = App.useApp()
  const mounted = useRef(true)
  useEffect(() => {
    mounted.current = true
    return () => { mounted.current = false }
  }, [])
  const currentSelection = retainPageSelection(selection, items.map(identify))
  // 渲染时同步清除离页标识，避免后续刷新重新选中历史记录。
  if (currentSelection !== selection) setSelection(currentSelection)
  const ids = new Set(currentSelection)
  const selected = items.filter(item => ids.has(identify(item)))
  const all = selected.length === items.length && items.length > 0
  const busy = !!pending || disabled

  function signature(command: RowCommand<T>, item: T) {
    const version = 'row_version' in item ? item.row_version : 'draft_revision' in item ? item.draft_revision : null
    return JSON.stringify([command.label, identify(item), version])
  }
  // 刷新后只允许重新确认仍在本页、版本未变且当前有权限操作的失败项。
  const retry = commands.find(command => command.label === failure?.label)
  const retryRows = retry && failure ? items.filter(item =>
    failure.errors.has(signature(retry, item)) && (!retry.available || retry.available(item))) : []

  async function execute(command: RowCommand<T>, rows: T[]) {
    if (busy || !rows.length) return
    const names = rows.slice(0, 3).map(describe).join('、')
    const subject = rows.length === 1 ? names : names + (rows.length > 3 ? '…' : '') + '（共 ' + rows.length + ' 项）'
    if (!await confirm('确定' + command.label + '「' + subject + '」吗？' + command.impact, command.label, !!command.danger)) return
    if (!mounted.current) return
    setPending(command.label)
    setFailure(undefined)
    const errors = new Map<string, string>()
    const completed = new Set<string>()
    // 串行提交，复用结果未知的幂等键。会话失效或页面离开后不再发起后续写入。
    for (const item of rows) {
      if (!mounted.current) break
      const id = identify(item)
      const intent = signature(command, item)
      const key = keys.current.get(intent) ?? crypto.randomUUID()
      keys.current.set(intent, key)
      try {
        await command.run(item, key)
        keys.current.delete(intent)
        completed.add(id)
      } catch (error) {
        if (error instanceof DOMException && error.name === 'AbortError') return
        const reference = error instanceof ApiError && error.requestId ? ' · 请求标识 ' + error.requestId : ''
        errors.set(intent, describe(item) + ' · ' + errorMessage(error) + reference)
        if (error instanceof ApiError && [0, 401, 403, 429].includes(error.status)) break
      }
    }
    if (!mounted.current) return
    setPending('')
    setSelection(current => current.filter(id => !completed.has(id)))
    const summary = command.label + '成功 ' + completed.size + ' 项'
    if (errors.size) {
      const skipped = rows.length - completed.size - errors.size
      setFailure({ label: command.label, summary: summary + '，失败 ' + errors.size + ' 项，未执行 ' + skipped + ' 项。', errors })
    } else if (completed.size) void message.success(summary)
    if (command.removes && completed.size === items.length && onPageEmptied) onPageEmptied()
    else reload?.()
  }

  function buttons(rows: T[], batch: boolean) {
    return commands.map(command => {
      const eligible = rows.filter(item => !command.available || command.available(item))
      if (!eligible.length) return null
      const text = batch ? '批量' + command.label + '（' + eligible.length + '）' : command.label
      if (command.group) return <Dropdown key={command.label} trigger={['click']} disabled={busy} autoFocus
        menu={{ items: [{ key: command.label, label: text, danger: command.danger }], onClick: () => void execute(command, eligible) }}>
        <Button type="link" className="manage-trigger" disabled={busy} aria-haspopup="menu"
          aria-label={batch ? command.group : command.group + ' ' + describe(rows[0])}>
          {command.group}<Icon name="down" />
        </Button>
      </Dropdown>
      return <Button key={command.label} type={batch ? 'default' : 'link'} danger={command.danger}
        aria-label={batch ? text : text + ' ' + describe(rows[0])} disabled={busy}
        onClick={() => void execute(command, eligible)}>{text}</Button>
    })
  }

  async function copy() {
    try {
      await navigator.clipboard.writeText(selected.map(identify).join('\n'))
      void message.success('已复制 ' + selected.length + ' 个标识')
    } catch { void message.error('复制失败，请检查浏览器剪贴板权限。') }
  }

  const selectionColumn = {
    ...column('选择'), width: 60,
    render: (_: unknown, item: T) => {
      const id = identify(item)
      return <Checkbox aria-label={'选择 ' + describe(item)} checked={ids.has(id)} disabled={!!pending}
        onChange={event => setSelection(event.target.checked ? [...selected.map(identify), id] : currentSelection.filter(value => value !== id))} />
    },
  }
  const actionColumn = {
    ...column('操作'),
    render: (_: unknown, item: T) => <div className="row-actions" role="group" aria-label={describe(item) + ' 操作'} inert={!!pending}>
      {actions?.(item)}{buttons([item], false)}
    </div>,
  }
  function table(rows: T[], name: string) {
    return <div className="table-scroll" role="region" aria-label={name} tabIndex={0}>
      <Table<T> tableLayout={groupBy ? 'fixed' : 'auto'} className={'data-table' + (responsive ? ' responsive-table' : '')} pagination={false}
        rowKey={identify} dataSource={rows} rowClassName={item => ids.has(identify(item)) ? 'ant-table-row-selected' : ''}
        columns={[...(selectable ? [selectionColumn] : []), ...columns, ...((actions || commands.length) ? [actionColumn] : [])]} />
    </div>
  }
  return <>
    {selectable && <div className="selection-bar actions" role="group" aria-label={label + '批量操作'}>
      <Checkbox indeterminate={!all && !!selected.length} checked={all} disabled={!!pending}
        onChange={() => setSelection(all ? [] : items.map(identify))}>全选本页</Checkbox>
      <span className="muted" role="status">{pending ? '正在' + pending + '…' : '已选 ' + selected.length + ' 项'}</span>
      {groupBy && groupMode === 'host' && groups.size > 1 && <Button className="toggle-groups" type="text"
        onClick={() => setCollapsed(anyCollapsed ? new Set() : new Set(groups.keys()))}>
        {anyCollapsed ? '展开全部主机' : '收起全部主机'}
      </Button>}
      {!!selected.length && <>
        <Button type="text" disabled={!!pending} onClick={() => setSelection([])}>取消选择</Button>
        <Button onClick={copy}>复制标识</Button>
        {buttons(selected, true)}
      </>}
    </div>}
    {failure && <Alert type="error" showIcon closable onClose={() => setFailure(undefined)} title={failure.summary}
      description={<>
        <ul>{Array.from(failure.errors, ([key, error]) => <li key={key}>{error}</li>)}</ul>
        {retryRows.length < failure.errors.size && <p>部分记录已变化或不在本页，请核对最新状态后单独处理。</p>}
        {retry && retryRows.length > 0 && <Button disabled={busy} onClick={() => void execute(retry, retryRows)}>
          仅重试失败项（{retryRows.length}）
        </Button>}
      </>} />}
    {!groupBy ? table(items, label) : Array.from(groups, ([name, rows]) => {
      const date = groupMode === 'date'
      const open = date || !collapsed.has(name)
      const checked = rows.filter(row => ids.has(identify(row))).length
      return <div key={name} className={date ? 'table-group' : 'table-group host-group'}>
        {date ? <h3 className="day-divider"><Icon name="calendar" size={16} />{name} 本地时间</h3> :
          <div className="host-heading">
            {selectable && <Checkbox aria-label={'选择本页主机 ' + name + ' 的全部记录'} disabled={!!pending}
              checked={checked === rows.length} indeterminate={checked > 0 && checked < rows.length}
              onChange={event => {
                const next = new Set(selected.map(identify))
                for (const row of rows) {
                  if (event.target.checked) next.add(identify(row))
                  else next.delete(identify(row))
                }
                setSelection([...next])
              }} />}
            <button type="button" className="host-toggle" aria-expanded={open} onClick={() => {
              const next = new Set(collapsed)
              if (open) next.add(name)
              else next.delete(name)
              setCollapsed(next)
            }}>
              <span className="host-icon"><Icon name="server" size={20} /></span>
              <strong>{name}</strong>
              <span className="host-count">{checked > 0 && <span>已选 {checked} 条</span>}本页 {rows.length} 条</span>
              <Icon name="down" />
            </button>
          </div>}
        {open && table(rows, name + ' · ' + label)}
      </div>
    })}
  </>
}

export function EditName({ path, item, csrf, reload }: {
  path: string; item: NameRecord; csrf: string; reload: () => void
}) {
  const [draft, setDraft] = useState<NameDraft>()
  const [pending, setPending] = useState(false)
  const [error, setError] = useState('')
  const [conflict, setConflict] = useState(false)
  const [reconciled, setReconciled] = useState(false)
  const { message } = App.useApp()
  const confirm = useConfirm()
  const dirty = draft?.name !== draft?.original
  async function close() {
    if (pending || (dirty && !await confirm('关闭后会丢失未保存的显示名称。', '放弃修改'))) return
    setDraft(undefined)
  }
  async function save() {
    if (!draft || pending || conflict) return
    setPending(true); setError('')
    try {
      await requestAPI(path + '/' + item.id, jsonRequest('PATCH', { display_name: draft.name, row_version: draft.version }), csrf)
      setDraft(undefined)
      void message.success('显示名称已保存')
      reload()
    } catch (failure) {
      setError(errorMessage(failure))
      if (failure instanceof ApiError && [404, 409].includes(failure.status)) setConflict(true)
    } finally { setPending(false) }
  }
  async function readLatest() {
    if (!draft || pending) return
    setPending(true); setError('')
    try {
      const latest = await requestAPI<NameRecord>(path + '/' + encodeURIComponent(item.id))
      const next = reconcileNameEdit(draft, latest, item.id)
      if (!next) throw new ApiError('记录已删除或最新版本不可用，无法继续保存。', 404)
      setDraft(next); setConflict(false); setReconciled(true)
    } catch (failure) { setError(errorMessage(failure)) } finally { setPending(false) }
  }
  return <>
    <Button type="link" aria-label={'编辑名称 ' + item.id} onClick={() => {
      setError(''); setConflict(false); setReconciled(false)
      const name = item.display_name ?? ''
      setDraft({ name, original: name, version: item.row_version ?? 0 })
    }}>编辑名称</Button>
    <Modal title="编辑显示名称" open={!!draft} okText="保存" okButtonProps={{ disabled: conflict }} confirmLoading={pending} onOk={save}
      onCancel={close}>
      <form data-unsaved={dirty} onSubmit={event => { event.preventDefault(); void save() }}>
        <p>只影响名称，保留原始输入和快照。留空恢复默认显示。</p>
        <Input aria-label="显示名称" maxLength={80} value={draft?.name ?? ''} disabled={pending}
          onChange={event => draft && setDraft({ ...draft, name: event.target.value })} />
        {conflict && <Alert type="warning" showIcon title="记录已更新，请先读取最新名称"
          description="已保留本次输入，读取最新版本并核对后可以再次保存。"
          action={<Button disabled={pending} onClick={() => void readLatest()}>读取最新名称并核对</Button>} />}
        {reconciled && !conflict && draft && <Alert type="info" showIcon title="已读取最新名称，请核对再保存"
          description={`当前服务器名称：${draft.original || '（默认名称）'}；版本：${draft.version}。`} />}
        {error && <p role="alert" className="error-message">{error}</p>}
      </form>
    </Modal>
  </>
}
