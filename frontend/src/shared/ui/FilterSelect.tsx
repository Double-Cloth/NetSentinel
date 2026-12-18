import { Select, type SelectProps } from 'antd'
import { useEffect, useRef, useState } from 'react'

// URL 筛选仍由 FormData 单次读取。清空同一路径的未提交条件时也要同步复位。
export function FilterSelect({ name, defaultValue = '', ...props }: SelectProps<string> & { name: string }) {
  const [value, setValue] = useState(defaultValue ?? '')
  const field = useRef<HTMLInputElement>(null)
  useEffect(() => {
    const form = field.current?.form
    const reset = () => setValue('')
    form?.addEventListener('reset', reset)
    return () => form?.removeEventListener('reset', reset)
  }, [])
  return <>
    <Select {...props} value={value} onChange={setValue} />
    <input ref={field} type="hidden" name={name} value={value} />
  </>
}
