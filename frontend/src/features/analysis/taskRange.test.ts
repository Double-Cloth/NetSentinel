import { expect, it } from 'vitest'
import { eventRange } from './taskPresentation'

it('日志时段保留微秒，同日省略重复日期，同一时刻只显示一次', () => {
  expect(eventRange({ first_event_us: 0, last_event_us: 0 })).toBe('1970-01-01 00:00:00')
  expect(eventRange({ first_event_us: 1, last_event_us: 999 })).toBe('1970-01-01 00:00:00.000001 至 00:00:00.000999')
  expect(eventRange({ first_event_us: -1, last_event_us: 0 })).toBe('1969-12-31 23:59:59.999999 至 1970-01-01 00:00:00')
})
