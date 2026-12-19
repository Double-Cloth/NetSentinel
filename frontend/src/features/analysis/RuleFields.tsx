import { Button, Input, Select } from 'antd'
import { Icon } from '../../shared/ui/Icon'
import { useConfirm } from '../../shared/ui/useConfirm'
import { fieldName, displayValue } from './explainFinding'
import { changeDetection, defaultTerm, fieldsFor, operatorsFor, type Predicate, type Term } from './ruleForm'
import { ruleKinds, severityNames, type RuleSpec } from './types'

const options = (fields: string[]) => fields.map(value => ({ value, label: fieldName(value) }))
const labels = (items: Record<string, string>) => Object.entries(items).map(([value, label]) => ({ value, label }))

function ConditionFields({ title, source, value, update }: {
  title: string; source: string; value: Predicate; update: (next: Predicate) => void
}) {
  const terms = 'all' in value ? value.all : 'any' in value ? value.any : [value]
  const any = 'any' in value
  const kinds = source === 'ssh' ? ['ssh.auth_failed', 'ssh.auth_success'] : ['http.access']
  function replace(items: Term[]) {
    update('field' in value && items.length === 1 ? items[0] : any ? { any: items } : { all: items })
  }
  return <div className="field full">
    <div className="field-heading">
      <strong>{title}</strong>
      {terms.length > 1 && <Select aria-label={title + '匹配方式'} value={any ? 'any' : 'all'}
        options={labels({ all: '满足全部条件', any: '满足任一条件' })}
        onChange={mode => update(mode === 'all' ? { all: terms } : { any: terms })} />}
      <Button type="link" icon={<Icon name="plus" size={14} />} onClick={() => replace([...terms,
        defaultTerm(source, source === 'ssh' ? 'user.name' : 'http.path')])}>添加条件</Button>
    </div>
    {terms.map((term, i) => {
      const { field, op, value: target } = term
      const name = title + (i + 1)
      const set = (next: Term) => replace(terms.map((item, index) => index === i ? next : item))
      const numeric = field === 'http.status' || field === 'http.bytes_sent'
      return <div className="condition-row" key={i}>
        <Select aria-label={name + '字段'} value={field} options={options(fieldsFor(source).fields)}
          onChange={key => set(defaultTerm(source, key))} />
        <Select aria-label={name + '运算符'} value={op} options={labels(operatorsFor(field))} onChange={op => set({ ...term, op })} />
        {typeof target === 'boolean' ? <Select aria-label={name + '取值'} value={String(target)}
          options={labels({ true: '是', false: '否' })} onChange={v => set({ ...term, value: v === 'true' })} />
          : field === 'kind' ? <Select aria-label={name + '取值'} value={String(target)}
            options={kinds.map(value => ({ value, label: displayValue(field, value) }))} onChange={value => set({ ...term, value })} />
            : <Input aria-label={name + '取值'} value={target ?? ''} required type={numeric ? 'number' : 'text'}
              placeholder={op === 'regex' ? '正则表达式' : '比较值'} onChange={event => {
                const v = event.target.value
                if (numeric && !Number.isSafeInteger(Number(v))) {
                  event.target.setCustomValidity('请输入安全范围内的整数。更大的整数请切换至 JSON 编辑。')
                  event.target.reportValidity()
                  event.target.setCustomValidity('')
                  return
                }
                event.target.setCustomValidity('')
                set({ ...term, value: numeric ? v ? Number(v) : null : v })
              }} />}
        {terms.length > 1 && <Button type="text" aria-label={'移除' + name} icon={<Icon name="close" size={15} />}
          onClick={() => replace(terms.filter((_, index) => index !== i))} />}
      </div>
    })}
    <small>{title === '完成条件' ? '达到开始次数后，再匹配一次即告警。' : '依次选择日志字段、比较方式和目标值。只统计匹配的事件。'}</small>
  </div>
}

export function RuleFields({ spec, locked, onChange }: { spec: RuleSpec; locked: boolean; onChange: (next: RuleSpec) => void }) {
  const confirm = useConfirm()
  const { source, type, stages } = spec
  const fields = fieldsFor(source)
  const patch = (changes: Partial<RuleSpec>) => onChange({ ...spec, ...changes })
  const count = stages ? stages[0].min_count : spec.threshold
  function updateStage(index: number, changes: { where?: Predicate; min_count?: number }) {
    patch({ stages: stages?.map((stage, i) => i === index ? { ...stage, ...changes } : stage) })
  }
  return <div className="rule-fields">
    <div className="rule-basics">
      <h3><Icon name="layers" />基本信息</h3>
      <div className="field full"><label htmlFor="rule-id">规则 ID</label>
        <Input id="rule-id" required readOnly={locked} value={spec.rule_id} maxLength={64} pattern="[A-Za-z0-9][A-Za-z0-9_\-]{0,63}"
          spellCheck={false} placeholder="例如 WEB-101" onChange={event => patch({ rule_id: event.target.value })} />
        <small>{locked ? '已保存的规则 ID 固定，用于关联各次修订。' : '唯一编号，以字母或数字开头，可含下划线和短横线，最多 64 位。'}</small></div>
      <div className="field full"><label htmlFor="rule-name">规则名称</label>
        <Input id="rule-name" required maxLength={256} value={spec.name} placeholder="简述需要关注的行为"
          onChange={event => patch({ name: event.target.value })} />
        <small>显示在规则列表和命中告警中。</small></div>
      <div className="field"><label htmlFor="rule-source">日志来源</label>
        <Select id="rule-source" value={source} options={labels({ ssh: 'SSH', nginx: 'Nginx' })}
          onChange={async next => {
            if (await confirm('切换来源会重置分组、匹配条件和去重字段。', '切换来源')) onChange(changeDetection(spec, next, type))
          }} />
        <small>决定可用的日志字段。</small></div>
      <div className="field"><label htmlFor="rule-severity">严重性</label>
        <Select id="rule-severity" value={spec.severity} options={labels(severityNames)} onChange={severity => patch({ severity })} />
        <small>命中后的告警等级。</small></div>
      <div className="field full"><label htmlFor="rule-description">规则说明（可选）</label>
        <Input.TextArea id="rule-description" rows={2} value={spec.description ?? ''} onChange={event => patch({ description: event.target.value })} />
        <small>记录检测目的或排查建议，不参与匹配。</small></div>
    </div>
    <div className="rule-detection">
      <h3><Icon name="filter" />检测条件</h3>
      <div className="field"><label htmlFor="rule-type">检测方式</label>
        <Select id="rule-type" value={type} options={labels(ruleKinds)} onChange={async next => {
          if (type !== 'count' && !await confirm('切换后将移除' + (stages ? '完成条件' : '去重字段') + '，保留首个条件和阈值。', '切换方式')) return
          onChange(changeDetection(spec, source, next))
        }} />
        <small>{{ count: '累计匹配的事件次数。', distinct: '相同取值只计算一次。', sequence: '按开始、完成的顺序判断。' }[type]}</small></div>
      <div className="field"><label htmlFor="rule-window">时间窗口（秒）</label>
        <Input id="rule-window" required value={spec.window_seconds || ''} type="number" min={1} max={86400}
          onChange={event => patch({ window_seconds: Number(event.target.value) })} />
        <small>每次向前统计 1–86400 秒。</small></div>
      <div className="field full"><label htmlFor="rule-groups">分组字段</label>
        <Select id="rule-groups" mode="multiple" aria-required maxCount={4} value={spec.group_by}
          options={options(fields.groups)} onChange={group_by => patch({ group_by })} />
        <small>选择 1–4 项。只有这些字段的值都相同，事件才会一起统计。</small></div>
      <ConditionFields title={stages ? '开始条件' : '匹配条件'} source={source} value={(stages ? stages[0].where : spec.where) as Predicate}
        update={where => stages ? updateStage(0, { where }) : patch({ where })} />
      {stages && <ConditionFields title="完成条件" source={source} value={stages[1].where as Predicate}
        update={where => updateStage(1, { where })} />}
      {type === 'distinct' && <div className="field"><label htmlFor="rule-distinct">去重字段</label>
        <Select id="rule-distinct" value={spec.distinct_field} options={options(fields.distinct)} onChange={distinct_field => patch({ distinct_field })} />
        <small>按此字段区分不同对象。</small></div>}
      <div className="field"><label htmlFor="rule-count">{stages ? '最少开始次数' : type === 'distinct' ? '不同值数量' : '触发次数'}</label>
        <Input id="rule-count" type="number" min={1} max={10000} required value={count || ''} onChange={event => {
          const threshold = Number(event.target.value)
          if (stages) updateStage(0, { min_count: threshold })
          else patch({ threshold })
        }} />
        <small>{stages ? '达到后等待完成事件。' : '达到该数量时触发告警。'}范围 1–10000。</small></div>
    </div>
  </div>
}
