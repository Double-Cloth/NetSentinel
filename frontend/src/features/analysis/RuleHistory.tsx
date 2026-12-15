import { useState } from 'react'
import { formatTime, useAPI, type Page } from '../../shared/api/business'
import { Pagination, QueryState } from '../../shared/ui/QueryState'
import type { DatasetNavigation } from '../datasets/DatasetsPanel'
import { decodeRuleJSON, ruleDifferences } from './ruleSpec'
import type { PublishedRule } from './types'

type HistoryProps = { id: string; version: string; search: string } & DatasetNavigation

export function RuleHistory({ id, version, search, go, onNavigate }: HistoryProps) {
  const [offset, setOffset] = useState(0)
  const path = '/rules/' + id + '/versions'
  const current = useAPI<PublishedRule>(path + '/' + version, { decode: decodeRuleJSON })
  const history = useAPI<Page<PublishedRule>>(path + '?offset=' + offset)
  const compare = new URLSearchParams(search).get('compare') ?? (Number(version) > 1 ? String(Number(version) - 1) : '')
  const previous = useAPI<PublishedRule>(path + '/' + encodeURIComponent(compare), { enabled: !!compare && compare !== version, decode: decodeRuleJSON })
  const changes = previous.data && current.data && ruleDifferences(previous.data.snapshot.spec, current.data.snapshot.spec)
  return <>
    <p><a href="/rules" onClick={event => onNavigate(event, '/rules')}>返回规则库</a></p>
    <section className="panel" aria-labelledby="version-heading">
      <h2 id="version-heading">{id} · 发布版本 v{version}</h2>
      <QueryState {...current} retry={current.reload} />
      {current.data && <>
        <p>{current.data.name} · {current.data.source.toUpperCase()} · 引擎语义 {current.data.snapshot.engine_semantics_version}</p>
        <p>发布者 {current.data.published_by_username ?? current.data.published_by ?? '系统内置'} · {formatTime(current.data.published_at_us)}
          {current.data.draft_revision != null && ' · 草稿修订 ' + current.data.draft_revision}</p>
        <details><summary>查看固定配置与摘要</summary><pre>{JSON.stringify(current.data.snapshot.spec, null, 2)}</pre>
          <p className="rule-validation">SHA-256 <code>{current.data.snapshot.spec_hash}</code></p></details>
      </>}
    </section>
    <section className="panel" aria-labelledby="compare-heading">
      <h2 id="compare-heading">版本差异</h2>
      <form key={compare} className="filter-form" method="get" action={path + '/' + version} onSubmit={event => {
        event.preventDefault()
        const value = String(new FormData(event.currentTarget).get('compare'))
        go(path + '/' + version + '?compare=' + encodeURIComponent(value))
      }}><div className="field"><label htmlFor="compare-version">与哪个版本比较</label>
        <input id="compare-version" name="compare" type="number" min="1" step="1" required defaultValue={compare} /></div>
        <button type="submit">比较版本</button>
      </form>
      {!compare ? <p>输入版本号，可与 v{version} 比较。</p> : compare === version ? <p role="status">选择了相同版本，配置一致。</p> :
        <><QueryState {...previous} retry={previous.reload} />
          {changes && (changes.length ? <div className="table-scroll" role="region" aria-labelledby="compare-heading" tabIndex={0}>
            <table className="data-table"><thead><tr><th scope="col">变更字段</th><th scope="col">v{compare}</th><th scope="col">v{version}</th></tr></thead>
              <tbody>{changes.map(change => <tr key={change.label}><th scope="row">{change.label}</th>
                <td><pre>{change.before}</pre></td><td><pre>{change.after}</pre></td></tr>)}</tbody></table>
          </div> : <p role="status">两个版本的配置一致。</p>)}
        </>}
    </section>
    <section className="panel" aria-labelledby="history-heading"><h2 id="history-heading">发布历史</h2>
      <QueryState {...history} retry={history.reload} />
      {history.data && <><ul className="recent-list">{history.data.items.map(entry => {
        const link = path + '/' + entry.snapshot.version
        return <li key={entry.snapshot.version}><a href={link} aria-current={String(entry.snapshot.version) === version ? 'page' : undefined}
          onClick={event => onNavigate(event, link)}>v{entry.snapshot.version} · {entry.name}</a>
          <span>{entry.published_by_username ?? entry.published_by ?? '系统内置'} · {formatTime(entry.published_at_us)}</span></li>
      })}</ul>
        <Pagination offset={offset} count={history.data.items.length} hasMore={history.data.has_more} pageSize={history.data.limit} onPage={setOffset} /></>}
    </section>
  </>
}
