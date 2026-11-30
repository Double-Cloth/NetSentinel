export function QueryState({ loading, error, retry }: { loading: boolean; error?: string; retry: () => void }) {
  if (loading) return <p role="status">正在加载…</p>
  if (error) return <div><p role="alert" className="error-message">{error}</p><button type="button" onClick={retry}>重新加载</button></div>
  return null
}

export function Pagination({ offset, count, hasMore, onPage, pageSize = 25 }: { offset: number; count: number; hasMore: boolean; onPage: (offset: number) => void; pageSize?: number }) {
  return <div className="pagination" aria-label="分页">
    <button type="button" disabled={offset === 0} onClick={() => onPage(Math.max(0, offset - pageSize))}>上一页</button>
    <span role="status">{count ? `${offset + 1}—${offset + count} 条` : '0 条'}</span>
    <button type="button" disabled={!hasMore} onClick={() => onPage(offset + pageSize)}>下一页</button>
  </div>
}
