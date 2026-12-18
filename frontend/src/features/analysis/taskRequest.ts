import type { Dataset } from '../datasets/types'
import type { PublishedRule } from './types'

export type RuleSelection = Pick<PublishedRule, 'rule_id' | 'name' | 'source'> & { version: number }
export type RuleSelectionMode = 'default' | 'explicit'

export function buildTaskRequest(dataset: Dataset, mode: RuleSelectionMode, selection: RuleSelection[]) {
  if (dataset.deleted || dataset.status !== 'ready' || dataset.valid_lines < 1) throw new Error('请选择有有效事件的就绪数据集。')
  if (mode === 'default') return { dataset_id: dataset.id }
  if (selection.length < 1 || selection.length > 100) throw new Error('请指定 1—100 条已发布规则。')
  const source = dataset.format.split('_')[0]
  const ordered = [...selection].sort((left, right) => left.rule_id < right.rule_id ? -1 : left.rule_id > right.rule_id ? 1 : 0)
  for (let index = 0; index < ordered.length; index++) {
    const entry = ordered[index]
    if (!entry.rule_id || entry.source !== source || !Number.isSafeInteger(entry.version) || entry.version < 1) {
      throw new Error('所选规则版本与数据集不兼容，请重新选择。')
    }
    if (index && entry.rule_id === ordered[index - 1].rule_id) throw new Error('同一规则只能选择一个版本。')
  }
  return { dataset_id: dataset.id, rules: ordered.map(({ rule_id, version }) => ({ rule_id, version })) }
}
