import { useEffect, useRef, useState } from 'react'
import { Button } from 'antd'
import { formatTime, useLogPurge, type Page } from '../../shared/api/business'
import { Icon } from '../../shared/ui/Icon'
import type { ConversationInfo } from './conversation'

interface Props {
  active?: string
  overlay: boolean
  page?: Page<ConversationInfo>
  loading: boolean
  disabled: boolean
  error?: string
  reload: () => void
  onPage: (offset: number) => void
  onSelect: (id: string) => void
  onDelete: (item: ConversationInfo) => Promise<boolean>
}

export function ConversationHistory({ active, overlay, page, loading, disabled, error, reload, onPage, onSelect, onDelete }: Props) {
  const [review, setReview] = useState<ConversationInfo>()
  const back = useRef<HTMLElement>(null)
  const cancel = useRef<HTMLButtonElement>(null)
  const title = useRef<HTMLHeadingElement>(null)
  useLogPurge(true, () => setReview(undefined))
  useEffect(() => {
    if (review) cancel.current?.focus()
    else if (back.current?.isConnected) back.current.focus()
    else if (overlay || back.current) title.current?.focus()
  }, [review, overlay])

  return <aside className="agent-history" aria-label="历史对话" onKeyDown={event => {
    if (review && event.key === 'Escape') {
      event.preventDefault()
      event.stopPropagation()
      if (!disabled) setReview(undefined)
    }
  }}>
    <div className="agent-history-heading">
      <h3 ref={title} tabIndex={-1}>历史对话</h3>
      <Button type="text" aria-label="刷新历史对话" title="刷新历史对话" icon={<Icon name="refresh" size={16} />}
        onClick={reload} disabled={loading || disabled} />
    </div>
    {error && <div className="agent-failure" role="alert">{error}</div>}
    {review && <div className="agent-delete">
      <strong>删除「{review.title}」？</strong>
      <small>删除后无法恢复。</small>
      <div className="actions">
        <Button ref={cancel} disabled={disabled} onClick={() => setReview(undefined)}>取消</Button>
        <Button danger disabled={disabled} onClick={async () => {
          if (await onDelete(review)) setReview(undefined)
        }}>确认删除</Button>
      </div>
    </div>}
    <div className="agent-history-list">
      {loading && !page && <small role="status">正在读取历史对话…</small>}
      {page && !page.items.length && !page.offset && <p className="agent-empty">发送消息后，对话会保存在这里。</p>}
      {page?.items.map(item => <div key={item.id} className="agent-history-row" data-active={item.id === active}>
        <button type="button" className="agent-select" disabled={disabled || !!review}
          aria-current={item.id === active || undefined} title={item.title} onClick={() => onSelect(item.id)}>
          <span>{item.title}</span>
          <small>{formatTime(item.updated_at_us).slice(5, 16)} · {Math.min(item.row_version, 30)} 轮</small>
        </button>
        <Button type="text" title="删除对话" aria-label={'删除对话 ' + item.title}
          disabled={disabled || !!review || !!error} icon={<Icon name="trash" size={16} />}
          onClick={event => { back.current = event.currentTarget; setReview(item) }} />
      </div>)}
    </div>
    {page && (page.has_more || page.offset > 0) && <div className="agent-history-pages">
      <Button disabled={!page.offset || disabled || !!review} onClick={() => onPage(Math.max(0, page.offset - page.limit))}>上一页</Button>
      <span>{Math.floor(page.offset / page.limit) + 1}</span>
      <Button disabled={!page.has_more || disabled || !!review} onClick={() => onPage(page.offset + page.limit)}>下一页</Button>
    </div>}
  </aside>
}
