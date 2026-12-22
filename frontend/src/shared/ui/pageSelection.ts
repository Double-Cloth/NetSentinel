// 只保留当前页仍存在的标识；离开本页后的记录重新出现时需要重新选择。
export function retainPageSelection(selection: string[], pageIDs: string[]) {
  const visible = new Set(pageIDs)
  const retained = selection.filter(id => visible.has(id))
  return retained.length === selection.length ? selection : retained
}
