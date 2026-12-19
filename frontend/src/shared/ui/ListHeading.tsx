import { Modal } from 'antd'
import { useRef, useState, type ReactNode } from 'react'
import { Icon } from './Icon'
import { CreateButton } from './QueryState'
import { useConfirm } from './useConfirm'

export function ListHeading({ title, action, icon = 'plus', wide, children }: {
  title: string; action: string; icon?: 'upload' | 'task' | 'plus'; wide?: boolean; children?: false | ((close: () => void) => ReactNode)
}) {
  const [open, setOpen] = useState(false)
  const body = useRef<HTMLDivElement>(null)
  const confirm = useConfirm()
  async function close() {
    if (body.current?.querySelector('form[aria-busy="true"]')) return
    if (body.current?.querySelector('form[data-unsaved="true"]') && !await confirm('关闭后会丢失本次填写的内容。', '放弃填写')) return
    setOpen(false)
  }
  return <div className="page-heading">
    <h1 id="page-heading" tabIndex={-1}>{title}</h1>
    {children && <>
      <CreateButton icon={<Icon name={icon} />} aria-haspopup="dialog" onClick={() => setOpen(true)}>{action}</CreateButton>
      <Modal open={open} title={action} footer={null} width={wide ? 960 : 700} centered={wide} destroyOnHidden
        getContainer={wide ? '.ant-app' : false} onCancel={close}>
        <div ref={body} className={wide ? 'list-dialog setup-dialog' : 'list-dialog'}>{children(close)}</div>
      </Modal>
    </>}
  </div>
}
