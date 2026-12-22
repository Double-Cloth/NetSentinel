import { renderToStaticMarkup } from 'react-dom/server'
import { expect, it } from 'vitest'
import { AlertGroup, AlertTriggerTime } from './AlertListContext'

it('短分组保持直接可读，长 IPv6 和账号保留在可展开内容中', () => {
  expect(renderToStaticMarkup(<AlertGroup values={['lab', 'ops']} />)).toBe('lab / ops')
  const values = ['lab-gateway', '2001:db8:abcd:1234:5678:90ab:cdef:1234', '<账户>'.repeat(20)]
  const html = renderToStaticMarkup(<AlertGroup values={values} />)
  expect(html).toContain('<details')
  expect(html).toContain('aria-label="完整分组"')
  expect(html).toContain(values[1])
  expect(html).toContain('&lt;账户&gt;'.repeat(20))
  expect(html).not.toContain('<账户>')
})

it('手机显示秒级时间，保留完整本地微秒和标准时间供核对', () => {
  const html = renderToStaticMarkup(<AlertTriggerTime value={1_234_567} />)
  expect(html).toContain('1970-01-01 00:00:01')
  expect(html).toContain('234567')
  expect(html).toContain('dateTime="1970-01-01T00:00:01.234Z"')
  expect(html).toContain('aria-label="查看完整触发时间"')
})

it('本地时区跨入五位年份时，摘要仍完整保留秒数', () => {
  const previous = process.env.TZ
  process.env.TZ = 'Asia/Shanghai'
  try {
    const html = renderToStaticMarkup(<AlertTriggerTime value={{ rawJSON:'253402300799999999' }} />)
    const summary = html.match(/<summary[^>]*>([\s\S]*?)<\/summary>/)?.[1]
    expect(summary).toContain('10000-01-01 07:59:59')
    expect(summary).not.toContain('.999999')
  } finally {
    if (previous === undefined) delete process.env.TZ
    else process.env.TZ = previous
  }
})

it('远期和负微秒时间不因数值转换溢出或向零取整而白屏', () => {
  const distant = renderToStaticMarkup(<AlertTriggerTime value={{ rawJSON:'253402300799999999' }} />)
  expect(distant).toContain('9999-12-31T23:59:59.999Z')
  const negative = renderToStaticMarkup(<AlertTriggerTime value={-1} />)
  expect(negative).toContain('1969-12-31T23:59:59.999Z')
  expect(negative).toContain('999999')
  expect(renderToStaticMarkup(<AlertTriggerTime value={Number.NaN} />)).toBe('—')
})
