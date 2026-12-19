import { useState } from 'react'

// 列表和轮询只展示摘要，展开时才格式化完整快照。
export function JSONDetails({ title, value }: { title: string; value: unknown }) {
  const [open, setOpen] = useState(false)
  return <details onToggle={event => setOpen(event.currentTarget.open)}>
    <summary>{title}</summary>
    {open && <pre>{JSON.stringify(value, null, 2)}</pre>}
  </details>
}
