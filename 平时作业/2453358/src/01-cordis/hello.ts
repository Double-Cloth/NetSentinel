import type { Context } from '@deepseek-ai/cordis'

export const name = 'hello'

export function apply(_ctx: Context) {
  if (process.env.FAIL_APPLY === '1') {
    const error = new Error('[2453358] apply exploded')
    console.error(error.message)
    throw error
  }
  console.log('[2453358] hello from my first plugin')
}
