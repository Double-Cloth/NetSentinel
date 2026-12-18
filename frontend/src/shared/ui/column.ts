// 小屏纵向排列表格时复用列标题，屏幕阅读器仍可访问原表头。
export function column(title: string) {
  return { title, key: title, onCell: () => ({ className: 'field-cell', 'data-label': title }) }
}
