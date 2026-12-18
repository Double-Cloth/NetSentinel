import { useCallback } from 'react'
import { App } from 'antd'

export function useConfirm() {
  const { modal } = App.useApp()
  return useCallback((content: string) => modal.confirm({
    title: '确认操作', content, okText: '确认继续', cancelText: '取消',
    okButtonProps: { danger: true }, focusable: { autoFocusButton: 'cancel' },
  }), [modal])
}
