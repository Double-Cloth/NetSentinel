import { Modal } from 'antd'
import { useRef, useState, type ReactNode } from 'react'
import { Icon } from './Icon'
import { CreateButton } from './QueryState'
import { useConfirm } from './useConfirm'

export function ListHeading({ title, action, icon, children }: {
  title: string; action: string; icon: 'upload' | 'task'; children?: false | ((close: () => void) => ReactNode)
}) {
  const [open, setOpen] = useState(false)
  const body = useRef<HTMLDivElement>(null)
  const confirm = useConfirm()
  async function close() {
    const form = body.current?.querySelector('form')
    if (form?.getAttribute('aria-busy') === 'true') return
    if (form?.dataset.unsaved === 'true' && !await confirm('关闭后会丢失本次填写的内容。', '放弃填写')) return
    setOpen(false)
  }
  return <div className="page-heading">
    <h1 id="page-heading" tabIndex={-1}>{title}</h1>
    {children && <>
      <CreateButton icon={<Icon name={icon} />} aria-haspopup="dialog" onClick={() => setOpen(true)}>{action}</CreateButton>
      <Modal open={open} title={action} footer={null} width={700} destroyOnHidden getContainer={false} onCancel={close}>
        <div ref={body} className="list-dialog">{children(close)}</div>
      </Modal>
    </>}
  </div>
}
