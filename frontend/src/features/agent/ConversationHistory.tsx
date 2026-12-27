import { useEffect, useLayoutEffect, useRef, useState } from 'react'
import { Button, Modal } from 'antd'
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
  const notice = useRef<HTMLParagraphElement>(null)
  const title = useRef<HTMLHeadingElement>(null)
  useLogPurge(true, () => setReview(undefined))
  useEffect(() => {
    if (overlay) title.current?.focus()
  }, [overlay])
  useLayoutEffect(() => {
    if (review && disabled) notice.current?.focus()
  }, [review, disabled])

  async function confirmDelete() {
    if (!review || disabled) return
    if (await onDelete(review)) {
      back.current = null
      setReview(undefined)
    }
  }

  return <aside className="agent-history" aria-label="历史对话" onKeyDown={event => {
    if (review && event.key === 'Escape' && !event.nativeEvent.isComposing) {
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
    {!review && error && <div className="agent-failure" role="alert">{error}</div>}
    {/* 展开和手机模式的助手在浏览器顶层，确认框须挂在同一个原生 dialog 内。 */}
    <Modal centered width={420} open={!!review} getContainer={false} destroyOnHidden
      title={<span className="agent-delete-title"><Icon name="trash" size={20} />删除对话？</span>}
      closable={false} mask={{ closable: !disabled }} keyboard={!disabled}
      onCancel={() => setReview(undefined)}
      afterOpenChange={visible => { if (visible) cancel.current?.focus() }}
      afterClose={() => {
        if (back.current?.isConnected && !error) back.current.focus()
        else title.current?.focus()
      }}
      footer={<>
        <Button ref={cancel} disabled={disabled} onClick={() => setReview(undefined)}>取消</Button>
        <Button type="primary" danger disabled={disabled} loading={disabled} onClick={confirmDelete}>确认删除</Button>
      </>}>
      <p className="agent-delete-message" ref={notice} tabIndex={-1}>删除后，「<strong>{review?.title}</strong>」中的所有消息将无法恢复。</p>
      {error && <div className="agent-failure" role="alert">{error}</div>}
    </Modal>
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
