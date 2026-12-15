import { useId, useRef, useState, type ReactNode } from 'react'
import { Icon } from './Icon'

export function FilterPanel({ params, children }: { params: URLSearchParams; children: ReactNode }) {
  const [open, setOpen] = useState(false)
  const id = useId()
  const toggle = useRef<HTMLButtonElement>(null)
  const count = Array.from(params).filter(([key, value]) => key !== 'limit' && key !== 'offset' && value).length
  return <search onKeyDown={event => {
    if (event.key !== 'Escape' || !open || !toggle.current?.offsetWidth) return
    event.stopPropagation()
    setOpen(false)
    toggle.current.focus()
  }}>
    <button ref={toggle} type="button" className="filter-toggle" aria-controls={id} aria-expanded={open} onClick={() => setOpen(value => !value)}>
      筛选条件{count > 0 && ` · 已应用 ${count} 项`}<Icon name="down" />
    </button>
    <div id={id}>{children}</div>
  </search>
}
