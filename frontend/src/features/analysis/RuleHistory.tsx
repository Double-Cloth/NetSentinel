import { ResourceTable } from '../../shared/ui/ResourceTable'
import { column } from '../../shared/ui/column'
import { decodeExactJSON } from '../../shared/api/client'
import { Button, Input, Table } from 'antd'
import { formatTime, useAPI, type Page } from '../../shared/api/business'
import { PageControls, QueryState } from '../../shared/ui/QueryState'
import { pageURL, withSearch, type Navigation } from '../../shared/ui/navigation'
import { describeRule } from './explainFinding'
import { ruleDifferences } from './ruleSpec'
import type { PublishedRule } from './types'

type HistoryProps = { id: string; version: string; search: string } & Navigation

export function RuleHistory({ id, version, search, go, onNavigate }: HistoryProps) {
  const params = new URLSearchParams(search)
  const offset = Number(params.get('offset') ?? 0)
  const path = '/rules/' + id + '/versions'
  const current = useAPI<PublishedRule>(path + '/' + version, { decode: decodeExactJSON })
  const history = useAPI<Page<PublishedRule>>(path + '?offset=' + offset)
  const compare = params.get('compare') ?? (Number(version) > 1 ? String(Number(version) - 1) : '')
  const previous = useAPI<PublishedRule>(path + '/' + encodeURIComponent(compare), { enabled: !!compare && compare !== version, decode: decodeExactJSON })
  const changes = previous.data && current.data && ruleDifferences(previous.data.snapshot.spec, current.data.snapshot.spec)
  return <>
    <section className="panel" aria-labelledby="version-heading">
      <h2 id="version-heading">{id} · 发布版本 v{version}</h2>
      <QueryState {...current} retry={current.reload} />
      {current.data && <>
        <p>{current.data.name} · {current.data.source.toUpperCase()}</p>
        <p>{describeRule(current.data.snapshot.spec)}</p>
        <p>发布者 {current.data.published_by_username ?? current.data.published_by ?? '系统内置'} · {formatTime(current.data.published_at_us)}
          {current.data.draft_revision != null && ' · 草稿修订 ' + current.data.draft_revision}</p>
        <details><summary>查看规则原文与校验信息</summary>引擎版本 {current.data.snapshot.engine_semantics_version}<pre>{JSON.stringify(current.data.snapshot.spec, null, 2)}</pre>
          <p className="rule-validation">SHA-256 <code>{current.data.snapshot.spec_hash}</code></p></details>
      </>}
    </section>
    <section className="panel" aria-labelledby="compare-heading">
      <h2 id="compare-heading">版本差异</h2>
      <form key={compare} className="filter-form" method="get" action={path + '/' + version} onSubmit={event => {
        event.preventDefault()
        const value = String(new FormData(event.currentTarget).get('compare'))
        params.set('compare', value)
        go(withSearch(path + '/' + version, params))
      }}><div className="field"><label htmlFor="compare-version">与哪个版本比较</label>
        <Input id="compare-version" name="compare" type="number" min="1" step="1" required defaultValue={compare} /></div>
        <Button htmlType="submit" type="primary">比较版本</Button>
      </form>
      {!compare ? <p>输入版本号，可与 v{version} 比较。</p> : compare === version ? <p role="status">选择了相同版本，配置一致。</p> :
        <><QueryState {...previous} retry={previous.reload} />
          {changes && (changes.length ? <div className="table-scroll" role="region" aria-labelledby="compare-heading" tabIndex={0}>
            <Table className="data-table" pagination={false} rowKey="label" dataSource={changes}
              columns={[
                { title: '变更字段', key: '变更字段', rowScope: 'row',
                  render: (_, change) => change.label.replace('谓词', '匹配条件') },
                { title: <>v{compare}</>, key: 'before',
                  render: (_, change) => {change.before} },
                { title: <>v{version}</>, key: 'after',
                  render: (_, change) => {change.after} },
              ]} />
          </div> : <p role="status">两个版本的配置一致。</p>)}
        </>}
    </section>
    <section className="panel" aria-labelledby="history-heading"><h2 id="history-heading">发布历史</h2>
      <QueryState {...history} retry={history.reload} />
      {history.data && <>
        <ResourceTable key={offset} label="发布历史" items={history.data.items}
          identify={entry => entry.rule_id + ' v' + entry.snapshot.version}
          columns={[
            { ...column('版本'), rowScope: 'row', render: (_, entry) => 'v' + entry.snapshot.version + ' · ' + entry.name },
            { ...column('发布者'), render: (_, entry) => entry.published_by_username ?? entry.published_by ?? '系统内置' },
            { ...column('发布时间'), render: (_, entry) => formatTime(entry.published_at_us) },
          ]}
          actions={entry => {
            const link = pageURL(path + '/' + entry.snapshot.version, new URLSearchParams(), offset)
            return <a href={link} aria-current={String(entry.snapshot.version) === version ? 'page' : undefined}
              onClick={event => onNavigate(event, link)}>查看版本</a>
          }} />
        <PageControls page={history.data} onPage={value => go(pageURL(path + '/' + version, params, value))} /></>}
    </section>
  </>
}
