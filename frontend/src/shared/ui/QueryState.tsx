import { Icon } from './Icon'

export function QueryState({ loading, error, retry, data }: { loading: boolean; data?: unknown; error?: string; retry: () => void }) {
  if (loading && data === undefined) return <p className="loading" role="status">正在加载…</p>
  if (error) return <div className="query-error"><p role="alert" className="error-message">{error}</p><button type="button" onClick={retry}><Icon name="refresh" size={16} />重新加载</button></div>
  return null
}

export function Pagination({ offset, count, hasMore, onPage, pageSize = 25 }: { offset: number; count: number; hasMore: boolean; onPage: (offset: number) => void; pageSize?: number }) {
  if (offset === 0 && !hasMore) return null
  return <div className="pagination" role="group" aria-label="分页">
    <button type="button" disabled={offset === 0} onClick={() => onPage(Math.max(0, offset - pageSize))}><Icon name="right" size={15} />上一页</button>
    <span role="status">{count ? `${offset + 1}—${offset + count} 条` : '0 条'}</span>
    <button type="button" disabled={!hasMore} onClick={() => onPage(offset + count)}>下一页<Icon name="right" size={15} /></button>
  </div>
}
