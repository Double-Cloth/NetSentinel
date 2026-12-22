import { renderToStaticMarkup } from 'react-dom/server'
import { expect, it } from 'vitest'
import { DispositionConfirmation } from './DispositionConfirmation'
import type { Alert } from './types'

const alert = { source_host:'lab-ssh', rule_name:'合成检测', assignee_username:'analyst',
  finding:{ rule_id:'R-003', rule_version:2, group_values:['lab-ssh', '2001:db8::1', '<ops>'] } } as Alert

it.each(['close', 'false_positive'] as const)('确认 %s 时展示实际目标和理由，保留文本转义', action => {
  const html = renderToStaticMarkup(<DispositionConfirmation alert={alert} action={action} reason={'已核对 <合成> 原文'} />)
  for (const text of ['lab-ssh', 'R-003 v2', '合成检测', '2001:db8::1', 'analyst', '已核对 &lt;合成&gt; 原文', '无法重新打开']) {
    expect(html).toContain(text)
  }
  expect(html).toContain(action === 'close' ? '确定关闭告警' : '确定标记误报')
  expect(html).not.toContain('<ops>')
})


it('处置理由保留多行和缩进，供确认时逐条核对', () => {
  const html = renderToStaticMarkup(<DispositionConfirmation alert={alert} action="close" reason={'第一行\n  第二行'} />)
  expect(html).toContain('class="action-reason"')
  expect(html).toContain('第一行\n  第二行')
})
