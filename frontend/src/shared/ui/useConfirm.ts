import { useCallback, useRef, type ReactNode } from 'react'
import { App } from 'antd'

export function useConfirm() {
  const { modal } = App.useApp()
  const open = useRef(false)
  return useCallback(async (content: ReactNode, action = '确认继续', danger = true) => {
    if (open.current) return false
    open.current = true
    try {
      return await modal.confirm({
        title: action, content, okText: action, cancelText: '取消',
        okButtonProps: { danger }, focusable: { autoFocusButton: 'cancel' },
      })
    } finally { open.current = false }
  }, [modal])
}
