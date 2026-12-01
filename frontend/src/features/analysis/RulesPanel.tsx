import { useAPI } from '../../shared/api/business'
import { QueryState } from '../../shared/ui/QueryState'
import type { Session } from '../../shared/api/session'
import { CountDrafts } from './CountDrafts'
import type { PublishedRule } from './types'

export function RulesPanel({ session }: { session: Session }) {
  const query = useAPI<PublishedRule[]>('/rules')
  return <>
    <p className="page-description">当前使用内置已发布的 R-001 v1。规则发布、启停和沙箱将在后续版本接入。</p>
    <QueryState {...query} retry={query.reload} />
    {query.data?.map(rule => <section className="panel" key={rule.rule_id} aria-labelledby="fixed-rule-heading">
      <h2 id="fixed-rule-heading">{rule.rule_id} · {rule.name}</h2>
      <p>来源 {rule.source.toUpperCase()} · 发布版本 {rule.snapshot.version} · 引擎语义 {rule.snapshot.engine_semantics_version}</p>
      <p>同一主机、来源 IP 和账户，在闭合的 300 秒窗口内累计至少 5 次认证失败时触发。每次分析使用固定内容，任务不会因后续部署而切换规则。</p>
      <details><summary>查看固定规则与摘要</summary><pre>{JSON.stringify(rule.snapshot.spec, null, 2)}</pre><code>{rule.snapshot.spec_hash}</code></details>
    </section>)}
    {session.permissions.includes('rules.validate') && query.data?.[0] && <CountDrafts session={session} initial={query.data[0].snapshot.spec} />}
  </>
}
