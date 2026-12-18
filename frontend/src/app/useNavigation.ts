import { useCallback, useEffect, useLayoutEffect, useRef, useState } from 'react'
import type { Navigation } from '../shared/ui/navigation'
import { useConfirm } from '../shared/ui/useConfirm'
import { detailReturn, matchRoute } from './modules'

type Position = { url: string; top: number; focus?: string }
type Entry = { index: number; trail: Position[]; position?: Position }
const currentURL = () => location.pathname + location.search
const dirty = () => !!document.querySelector('form[data-unsaved="true"]')

function readEntry(): Entry {
  const state = history.state
  return Number.isSafeInteger(state?.index) && Array.isArray(state?.trail) ? state : { index: 0, trail: [] }
}

function position(): Position {
  const active = document.activeElement
  const focus = active instanceof HTMLAnchorElement && active.closest('main') ? active.getAttribute('href') ?? undefined : undefined
  return { url: currentURL(), top: scrollY, focus }
}

// 列表和详情可能在异步响应后才出现。用户一旦开始操作就停止自动定位。
function restore(saved?: Position) {
  const heading = document.getElementById('page-heading')
  if (!saved) {
    window.scrollTo(0, 0)
    heading?.focus({ preventScroll: true })
    return
  }
  const observer = new MutationObserver(locate)
  const events = ['keydown', 'pointerdown', 'wheel', 'touchstart']
  const stop = () => {
    observer.disconnect()
    events.forEach(event => window.removeEventListener(event, stop))
    window.clearTimeout(timer)
  }
  function locate() {
    const link = saved?.focus && Array.from(document.querySelectorAll<HTMLAnchorElement>('main a'))
      .find(item => item.getAttribute('href') === saved.focus && item.offsetWidth)
    if (saved?.focus && !link) return
    if (link) link.focus({ preventScroll: true })
    window.scrollTo(0, saved?.top ?? 0)
    if (scrollY >= (saved?.top ?? 0) - 1) stop()
  }
  const timer = window.setTimeout(stop, 5000)
  events.forEach(event => window.addEventListener(event, stop, { passive: true }))
  observer.observe(document.body, { childList: true, subtree: true })
  locate()
  return stop
}

export function useNavigation() {
  const [url, setURL] = useState(currentURL)
  const route = matchRoute(url)
  const entry = useRef(readEntry())
  const [menuOpen, setMenuOpen] = useState(false)
  const confirm = useConfirm()
  const leave = useCallback(() => !dirty() || confirm('离开后将丢失未保存的输入。', '放弃修改并离开'), [confirm])
  const previous = entry.current.trail.at(-1)
  const back = route.detail ? detailReturn(route.parent, previous?.url, route.search) : undefined
  const restoreNext = useRef(false)

  useLayoutEffect(() => {
    document.title = 'NetSentinel · ' + route.title
    if (!restoreNext.current) return
    restoreNext.current = false
    return restore(entry.current.position)
  }, [url, route.title])

  useEffect(() => {
    const original = history.scrollRestoration
    history.scrollRestoration = 'manual'
    history.replaceState(entry.current, '')
    const unload = (event: BeforeUnloadEvent) => { if (dirty()) event.preventDefault() }
    const pop = async () => {
      const next = currentURL()
      if (next === url) return
      const target = readEntry()
      const changesPage = matchRoute(next).path !== route.path
      if (changesPage && !await leave()) {
        const delta = entry.current.index - target.index
        if (delta) history.go(delta)
        else history.replaceState(entry.current, '', url)
        return
      }
      if (currentURL() !== next) return
      entry.current = target
      restoreNext.current = changesPage
      setURL(next)
      setMenuOpen(false)
    }
    window.addEventListener('beforeunload', unload)
    window.addEventListener('popstate', pop)
    return () => {
      history.scrollRestoration = original
      window.removeEventListener('popstate', pop)
      window.removeEventListener('beforeunload', unload)
    }
  }, [url, route.path, leave])

  function go(target: string, link = false) {
    if (currentURL() !== url) return
    const next = matchRoute(target)
    const same = next.path === route.path
    setMenuOpen(false)
    if (target === url) {
      if (link) restore()
      return
    }
    const here = position()
    history.replaceState({ ...entry.current, position: here }, '')
    const returning = back?.href === target && previous?.url === target
    const sibling = route.kind === next.kind && ['version', 'task'].includes(route.kind)
    const trail = returning ? entry.current.trail.slice(0, -1)
      : same || sibling || (route.kind === 'new' && next.kind === 'edit') ? entry.current.trail
      : next.detail ? [...entry.current.trail.slice(-5), here] : []
    entry.current = { index: entry.current.index + 1, trail, position: returning ? previous : undefined }
    history.pushState(entry.current, '', target)
    restoreNext.current = !same || link
    setURL(target)
  }

  const onNavigate: Navigation['onNavigate'] = async (event, target) => {
    if (event.button !== 0 || event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) return
    event.preventDefault()
    if (matchRoute(target).path === route.path || await leave()) go(target, true)
  }
  return { route, back, onNavigate, go, menuOpen, setMenuOpen, leave }
}
