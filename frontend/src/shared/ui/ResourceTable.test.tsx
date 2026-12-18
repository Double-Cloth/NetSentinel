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
  const html = renderToStaticMarkup(<FilterForm params={params} label="筛选" path="/tasks" go={vi.fn()} time
    fields={[{ name: 'q', label: '名称' }, { name: 'status', label: '状态', options: { failed: '失败' } }]} />)
  expect(html).toContain('已应用 3 项')
  expect(html).toContain('value="host"')
  expect(html).toContain('value="failed"')
  expect(html).toContain('1970-01-01T00:00:02')
})
