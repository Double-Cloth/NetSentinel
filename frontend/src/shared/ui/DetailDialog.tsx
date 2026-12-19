import { Button, Modal } from 'antd'
import { useState, type ReactNode } from 'react'

// 详情渲染到表格外。关闭时释放长文本及按需请求，焦点由 Modal 还给触发按钮。
export function DetailDialog({ title, label = title, children }: { title: string; label?: string; children: ReactNode }) {
  const [open, setOpen] = useState(false)
  return <>
    <Button type="link" className="detail-trigger" aria-haspopup="dialog" onClick={() => setOpen(true)}>{label}</Button>
    <Modal title={title} open={open} onCancel={() => setOpen(false)} getContainer=".ant-app" centered
      width={620} destroyOnHidden footer={<Button onClick={() => setOpen(false)}>关闭</Button>}>
      <div className="detail-body">{children}</div>
    </Modal>
  </>
}
