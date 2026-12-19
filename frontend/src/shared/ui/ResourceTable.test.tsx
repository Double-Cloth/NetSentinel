import { renderToStaticMarkup } from 'react-dom/server'
import { expect, it, vi } from 'vitest'
import { ResourceTable, type RowCommand } from './ResourceTable'
import { FilterForm } from './FilterPanel'

const items = [{ id: 'A', ready: true }, { id: 'B', ready: false }]
const remove: RowCommand<typeof items[number]> = {
  label: '删除', impact: '移出列表', danger: true, available: item => item.ready, run: vi.fn(),
}

it('选择框和操作使用稳定标识，未结束或无权限的条目不提供删除', () => {
  const table = (managed: boolean) => renderToStaticMarkup(<ResourceTable label="任务" items={items}
    identify={item => item.id} columns={[]} commands={managed ? [remove] : []} />)
  expect(table(true)).toContain('全选本页')
  expect(table(true)).toContain('选择 B')
  expect(table(true)).toContain('删除 A')
  expect(table(true)).not.toContain('删除 B')
  expect(table(false)).not.toContain('删除')
  expect(remove.run).not.toHaveBeenCalled()
})

it('声明的文本、选项和时间字段回填 URL，分页与视图参数不计数', () => {
  const params = new URLSearchParams('q=host&status=failed&from_us=2000000&offset=25&limit=25&view=events')
  const render = (inline: boolean) => renderToStaticMarkup(<FilterForm inline={inline} params={params} label="筛选" path="/tasks" go={vi.fn()} time
    fields={[{ name: 'q', label: '名称' }, { name: 'status', label: '状态', options: { failed: '失败' } }]} />)
  expect(render(false)).toContain('已应用 3 项')
  const html = render(true)
  expect(html).toContain('value="host"')
  expect(html).toContain('value="failed"')
  expect(html).toContain('1970-01-01T00:00:02')
})

it('同一主机的非相邻记录合并，仍只有一组本页批量操作', () => {
  const html = renderToStaticMarkup(<ResourceTable label="告警" items={[
    { id: '1', host: 'edge' }, { id: '2', host: 'gateway' }, { id: '3', host: 'edge' },
  ]} identify={item => item.id} groupBy={item => item.host} columns={[]} />)
  expect(html.match(/class="[^"]*host-toggle/g)).toHaveLength(2)
  expect(html.match(/全选本页/g)).toHaveLength(1)
  expect(html).toContain('本页 2 条')
  expect(html).toContain('收起全部主机')
  expect(html).toContain('选择本页主机 edge 的全部记录')
  expect(html.match(/aria-expanded="true"/g)).toHaveLength(2)
  expect(html.match(/table-layout:fixed/g)).toHaveLength(2)
})

it('日期分隔不引入主机折叠操作', () => {
  const html = renderToStaticMarkup(<ResourceTable label="任务" items={items} identify={item => item.id}
    groupBy={item => item.ready ? '2026-12-18' : '2026-12-17'} groupMode="date" columns={[]} />)
  expect(html.match(/day-divider/g)).toHaveLength(2)
  expect(html).toContain('2026-12-18 本地时间')
  expect(html).not.toContain('host-toggle')
})

it('收起筛选时显示中文条件，已应用的编号在展开后可见', () => {
  const render = (inline: boolean) => renderToStaticMarkup(<FilterForm inline={inline} path="/alerts" label="告警" params={new URLSearchParams('status=open&rule_id=R-001')}
    fields={[{ name: 'status', label: '状态', options: { open: '待处置' } }, { name: 'rule_id', label: '规则', advanced: true }]} go={vi.fn()} />)
  const html = render(false)
  expect(html).toContain('aria-expanded="false"')
  expect(html).toContain('移除筛选 状态 待处置')
  expect(render(true)).toContain('class="advanced-filters" open=""')
})

it('筛选摘要准确展示不足一秒的本地时间范围', () => {
  const html = renderToStaticMarkup(<FilterForm path="/alerts" label="告警" time
    params={new URLSearchParams('from_us=-1&to_us=1')} go={vi.fn()} />)
  expect(html).toContain('1969-12-31 23:59:59.999999 本地时间')
  expect(html).toContain('1970-01-01 00:00:00.000001 本地时间')
})
