import { Alert, Button, Spin } from 'antd'
import { Icon } from './Icon'

export function QueryState({ loading, error, retry, data }: { loading: boolean; data?: unknown; error?: string; retry: () => void }) {
  if (loading && data === undefined) return <div className="loading" role="status"><Spin size="small" />正在加载…</div>
  if (error) return <Alert className="query-error" type="error" showIcon title={error}
    action={<Button onClick={retry} icon={<Icon name="refresh" size={16} />}>重新加载</Button>} />
  return null
}

export function Pagination({ offset, count, hasMore, onPage, pageSize = 25 }: { offset: number; count: number; hasMore: boolean; onPage: (offset: number) => void; pageSize?: number }) {
  if (offset === 0 && !hasMore) return null
  return <div className="pagination" role="group" aria-label="分页">
    <Button disabled={offset === 0} onClick={() => onPage(Math.max(0, offset - pageSize))}><Icon name="right" size={15} />上一页</Button>
    <span role="status">{count ? `${offset + 1}—${offset + count} 条` : '0 条'}</span>
    <Button disabled={!hasMore} onClick={() => onPage(offset + count)}>下一页<Icon name="right" size={15} /></Button>
  </div>
}
