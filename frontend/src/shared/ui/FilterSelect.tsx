import { Select, type SelectProps } from 'antd'
import { useState } from 'react'

// URL 筛选仍由 FormData 单次读取。清空和回填统一由 FilterForm 重建字段。
export function FilterSelect({ name, defaultValue = '', ...props }: SelectProps<string> & { name: string }) {
  const [value, setValue] = useState(defaultValue ?? '')
  return <>
    <Select {...props} value={value} onChange={setValue} />
    <input type="hidden" name={name} value={value} />
  </>
}
