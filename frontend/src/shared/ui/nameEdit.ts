export interface NameDraft {
  name: string
  original: string
  version: number
}

export interface NameRecord {
  id: string
  display_name?: string
  row_version?: number
  deleted?: boolean
}

// 最新详情必须属于同一条可编辑记录；未修改的名称跟随服务器值。
export function reconcileNameEdit(draft: NameDraft, latest: NameRecord, id: string): NameDraft | undefined {
  const version = latest.row_version
  if (latest.id !== id || latest.deleted || typeof version !== 'number' || !Number.isSafeInteger(version) || version < 0) return
  const original = latest.display_name ?? ''
  return { name: draft.name === draft.original ? original : draft.name, original, version }
}
