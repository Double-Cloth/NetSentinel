import { useEffect, useRef, useState } from 'react'
import { Alert, Button, Spin, type ButtonProps } from 'antd'
import type { Page } from '../api/business'
import { Icon } from './Icon'

export function CreateButton({ icon, ...props }: ButtonProps) {
  return <Button type="primary" icon={icon ?? <Icon name="plus" size={16} />} {...props} />
}

interface RefreshProps {
  children: string
  onClick: () => void
  loading?: boolean
  disabled?: boolean
}

export function RefreshButton({ children, onClick, loading, disabled }: RefreshProps) {
  return <Button type="text" className="refresh-button" icon={<Icon name="refresh" size={16} />}
    htmlType="button" loading={loading} disabled={disabled || loading} onClick={onClick}>{children}</Button>
}

export function QueryState({ loading, error, reload, data, retryAt, reference }: {
  loading: boolean; data?: unknown; error?: string; reference?: string; retryAt?: number; reload: () => void
}) {
  const [waiting, setWaiting] = useState(false)
  const retryButton = useRef<HTMLButtonElement | HTMLAnchorElement>(null)
  const retryArea = useRef<HTMLElement | null>(null)
  useEffect(() => {
    if (loading || !retryArea.current) return
    const area = retryArea.current
    retryArea.current = null
    // 手动重试会卸载按钮。仅在焦点随之丢失时恢复，避免打断用户后续操作。
    if (document.activeElement !== document.body || !area.isConnected) return
    const target = retryButton.current ?? area.querySelector<HTMLElement>('h1[tabindex], h2[tabindex], button.refresh-button:enabled')
    target?.focus({ preventScroll: true })
  }, [loading, error])
  useEffect(() => {
    let timer: number | undefined
    function update() {
      const remaining = (retryAt ?? 0) - Date.now()
      setWaiting(remaining > 0)
      if (remaining > 0) timer = window.setTimeout(update, Math.min(2147483647, remaining))
    }
    update()
    return () => window.clearTimeout(timer)
  }, [retryAt])
  if (loading && data === undefined) return <div className="loading" role="status"><Spin size="small" />正在加载…</div>
  if (error) return <Alert className="query-error" type="error" showIcon title={error}
    description={reference && <details><summary>排查信息</summary><code>{reference}</code></details>}
    action={<Button ref={retryButton} disabled={waiting} icon={<Icon name="refresh" size={16} />} onClick={event => {
      retryArea.current = event.currentTarget.closest('section, [role="dialog"], main')
      reload()
    }}>重新加载</Button>} />
  if (loading) return <span className="refreshing" aria-label="正在刷新"><Spin size="small" /></span>
  return null
}

export function Pagination({ offset, count, hasMore, onPage, pageSize = 25 }: { offset: number; count: number; hasMore: boolean; onPage: (offset: number) => void; pageSize?: number }) {
  if (offset === 0 && !hasMore) return null
  return <div className="pagination" role="group" aria-label="分页">
    <Button disabled={offset === 0} onClick={() => onPage(Math.max(0, offset - pageSize))}><Icon name="right" size={15} />上一页</Button>
    <span role="status">{count ? `${offset + 1}—${offset + count} 条` : '0 条'}</span>
    <Button disabled={!hasMore || !count || offset + count > 1_000_000} onClick={() => onPage(offset + count)}>下一页<Icon name="right" size={15} /></Button>
    {offset > 0 && count === 0 && <Button onClick={() => onPage(0)}>返回第一页</Button>}
    {hasMore && offset + count > 1_000_000 && <span>已达分页上限，请缩小筛选范围。</span>}
  </div>
}

export function PageControls({ page, onPage }: { page: Page<unknown>; onPage: (offset: number) => void }) {
  return <Pagination offset={page.offset} pageSize={page.limit} count={page.items.length} hasMore={page.has_more} onPage={onPage} />
}
