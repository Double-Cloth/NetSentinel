// 仅用于已校验结构和嵌套层数的 JSON。原文中字符串外的冒号数应等于解析后保留的字段数。
// JSON.parse 会覆盖重复字段，包括名称经转义后相同的字段。
export function hasDuplicateFields(raw: string, parsed: unknown) {
  function count(value: unknown): number {
    if (!value || typeof value !== 'object') return 0
    let total = 0
    for (const item of Object.values(value)) total += count(item)
    return total + (Array.isArray(value) ? 0 : Object.keys(value).length)
  }
  const tokens = raw.match(/"(?:[^"\\]|\\.)*"(?:\s*:)?/g)
  return tokens?.filter(token => token.endsWith(':')).length !== count(parsed)
}
