import { renderToStaticMarkup } from 'react-dom/server'
import { afterEach, expect, it, vi } from 'vitest'
import * as business from '../../shared/api/business'
import { AuditPanel } from './AuditPanel'

afterEach(() => vi.restoreAllMocks())

it('审计在 本地时间 零点分隔，保留微秒、筛选、页内顺序和统一选择栏', () => {
  const items = [1, 0, -1].map(us => ({
    id: String(us), created_at_us: us, actor_username: 'user' + us, action: 'dataset.purge',
    object_type: 'dataset', object_id: 'all', result: 'success', change: { batch_id: 'fixture-private' },
  }))
  const query = vi.spyOn(business, 'useAPI').mockReturnValue({
    data: { items, limit: 3, offset: 3, has_more: true }, loading: false, error: undefined, reload: vi.fn(),
  })
  const html = renderToStaticMarkup(<AuditPanel search="action=dataset.purge&limit=3&offset=3" go={vi.fn()} />)
  expect(query.mock.calls[0][0]).toBe('/audit-logs?action=dataset.purge&limit=3&offset=3')
  expect(html.match(/day-divider/g)).toHaveLength(2)
  expect(html).toMatch(/1970-01-01 本地时间.*00:00:00.000001.*user1.*user0.*1969-12-31 本地时间.*23:59:59.999999.*user-1/)
  expect(html.match(/全选本页/g)).toHaveLength(1)
  expect(html).toContain('下一页')
  expect(html.match(/aria-haspopup="dialog"/g)).toHaveLength(4)
  expect(html.match(/查看详情/g)).toHaveLength(3)
  expect(html).not.toMatch(/fixture-private|<details/)
  expect(html).toContain('data-label="结果与变更"')
})
