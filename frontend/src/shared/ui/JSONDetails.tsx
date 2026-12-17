import { useState, type ReactNode } from 'react'

// 列表和轮询只展示摘要，展开时才格式化完整快照。
export function JSONDetails({ title, value, children }: { title: string; value: unknown; children?: ReactNode }) {
  const [open, setOpen] = useState(false)
  return <details onToggle={event => setOpen(event.currentTarget.open)}>
    <summary>{title}</summary>
    {open && <><pre>{JSON.stringify(value, null, 2)}</pre>{children}</>}
  </details>
}
