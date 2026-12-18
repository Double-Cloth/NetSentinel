import type { MouseEvent } from 'react'

export interface Navigation {
  onNavigate: (event: MouseEvent<HTMLElement>, target: string) => void
  go: (target: string) => void
}

export function withSearch(path: string, params: URLSearchParams) {
  return params.size ? path + '?' + params : path
}

export function pageURL(path: string, params: URLSearchParams, offset: number, key = 'offset') {
  const next = new URLSearchParams(params)
  if (offset) next.set(key, String(offset))
  else next.delete(key)
  return withSearch(path, next)
}
