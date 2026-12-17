import { renderToStaticMarkup } from 'react-dom/server'
import { expect, it, vi } from 'vitest'
import { Pagination, QueryState } from './QueryState'
import { JSONDetails } from './JSONDetails'
import { FilterPanel, TimeRange } from './FilterPanel'

it('单页结果省略分页，越过末页仍能回退', () => {
  const render = (offset: number) => renderToStaticMarkup(<Pagination offset={offset} count={0} hasMore={false} onPage={vi.fn()} />)
  expect(render(0)).toBe('')
  expect(render(25)).toContain('上一页')
})

it('刷新保留内容并区分首次加载与失败重试', () => {
  expect(renderToStaticMarkup(<QueryState loading retry={vi.fn()} />)).toContain('正在加载')
  expect(renderToStaticMarkup(<QueryState loading data={[]} retry={vi.fn()} />)).toBe('')
  expect(renderToStaticMarkup(<QueryState loading={false} data={[]} error="连接失败" retry={vi.fn()} />)).toContain('重新加载')
})

it('折叠的快照不执行序列化', () => {
  const toJSON = vi.fn()
  const html = renderToStaticMarkup(<JSONDetails title="快照" value={{ toJSON }} />)
  expect(html).toContain('快照')
  expect(toJSON).not.toHaveBeenCalled()
})

it('筛选数量不含分页，回填 UTC 时间并约束结束时间', () => {
  const params = new URLSearchParams('offset=25&limit=25&from_us=1000000&rule_id=R-001')
  const html = renderToStaticMarkup(<FilterPanel params={params}><TimeRange prefix="alert" params={params} /></FilterPanel>)
  expect(html).toContain('已应用 2 项')
  expect(html).toContain('min="1970-01-01T00:00:01"')
})
