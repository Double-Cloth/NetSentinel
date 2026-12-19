import { renderToStaticMarkup } from 'react-dom/server'
import { expect, it, vi } from 'vitest'
import { Pagination, QueryState, RefreshButton } from './QueryState'
import { FilterSelect } from './FilterSelect'
import { JSONDetails } from './JSONDetails'
import { pageURL } from './navigation'
import { FilterForm, FilterPanel, TimeRange } from './FilterPanel'

it('单页结果省略分页，越过末页仍能回退', () => {
  const render = (offset: number) => renderToStaticMarkup(<Pagination offset={offset} count={0} hasMore={false} onPage={vi.fn()} />)
  expect(render(0)).toBe('')
  expect(render(25)).toContain('上一页')
})

it('刷新保留内容并区分首次加载与失败重试', () => {
  expect(renderToStaticMarkup(<QueryState loading retry={vi.fn()} />)).toContain('正在加载')
  expect(renderToStaticMarkup(<QueryState loading data={[]} retry={vi.fn()} />)).toContain('正在刷新')
  expect(renderToStaticMarkup(<QueryState loading={false} data={[]} error="连接失败" retry={vi.fn()} />)).toContain('重新加载')
})

it('折叠的快照不执行序列化', () => {
  const toJSON = vi.fn()
  const html = renderToStaticMarkup(<JSONDetails title="快照" value={{ toJSON }} />)
  expect(html).toContain('快照')
  expect(toJSON).not.toHaveBeenCalled()
})

it('筛选数量不含分页，回填 UTC 时间并约束结束时间', () => {
  const params = new URLSearchParams('offset=25&view=events&back=x&line=3&limit=25&from_us=1000000&rule_id=R-001')
  const html = renderToStaticMarkup(<FilterPanel params={params}><TimeRange prefix="alert" params={params} /></FilterPanel>)
  expect(html).toContain('已应用 2 项')
  expect(html).toContain('aria-haspopup="dialog"')
  expect(html).not.toContain('datetime-local')
  expect(renderToStaticMarkup(<TimeRange prefix="alert" params={params} />)).toContain('min="1970-01-01T00:00:01"')
})

it('选择器将 URL 初值保留在表单字段，提交接口值而非中文标签', () => {
  const html = renderToStaticMarkup(<FilterSelect id="task-status" name="status" defaultValue="failed"
    options={[{ value: '', label: '全部状态' }, { value: 'failed', label: '失败' }]} />)
  expect(html).toContain('role="combobox"')
  expect(html).toContain('失败')
  expect(html).toMatch(/<input type="hidden" name="status" value="failed"/)
})

it('跳页不修改生效条件，回到第一页移除偏移且不留下问号', () => {
  const params = new URLSearchParams('status=failed&limit=10')
  expect(pageURL('/tasks', params, 10)).toBe('/tasks?status=failed&limit=10&offset=10')
  expect(params.has('offset')).toBe(false)
  expect(pageURL('/tasks', new URLSearchParams('offset=25'), 0)).toBe('/tasks')
})

it('刷新按钮在表单内不提交，读取期间禁止重复触发', () => {
  const html = renderToStaticMarkup(<RefreshButton loading onClick={vi.fn()}>刷新记录</RefreshButton>)
  expect(html).toMatch(/<button[^>]*type="button"/)
  expect(html).toMatch(/<button[^>]*disabled/)
  expect(html).toContain('刷新记录')
})

it('清除和应用筛选使用各自的表单动作，默认提交优先应用筛选', () => {
  const html = renderToStaticMarkup(<FilterForm inline path="/alerts" label="筛选告警" params={new URLSearchParams()} go={vi.fn()}
    extra={<button type="submit" value="mine">只看我负责的</button>}><input name="rule_id" /></FilterForm>)
  expect(html).toContain('type="reset"')
  const first = html.indexOf('type="submit"')
  expect(first).toBeGreaterThan(0)
  const apply = html.indexOf('筛选告警', first)
  expect(apply).toBeGreaterThan(first)
  expect(apply).toBeLessThan(html.indexOf('value="mine"'))
})
