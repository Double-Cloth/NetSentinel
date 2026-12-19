import type { Session } from '../../shared/api/session'
import { Icon } from '../../shared/ui/Icon'
import { QueryState } from '../../shared/ui/QueryState'
import type { Navigation } from '../../shared/ui/navigation'
import { useAPI, type Page } from '../../shared/api/business'
import { SourceHealth, refreshSources, sourcePath, utcTime, type Source } from '../sources/source'
import { SuccessAge } from '../sources/SuccessAge'

export function RecentSources({ session, onNavigate }: Pick<Navigation, 'onNavigate'> & { session: Session }) {
  const query = useAPI<Page<Source>>('/log-sources?order=attention&limit=3', { pollWhen: refreshSources })
  return <section className="panel sources-preview" aria-labelledby="recent-sources-heading">
    <div className="section-heading"><h2 id="recent-sources-heading">日志源状态</h2><a href={sourcePath} onClick={event => onNavigate(event, sourcePath)}>查看全部来源<Icon name="arrow" size={16} /></a></div>
    <QueryState {...query} retry={query.reload} />
    {query.data && (query.data.items.length === 0
      ? <div className="overview-empty">
          <Icon name="database" size={26} /><strong>尚未配置日志源</strong>
          {session.permissions.includes('sources.manage')
            ? <a href={sourcePath} onClick={event => onNavigate(event, sourcePath)}>添加授权来源<Icon name="arrow" size={16} /></a>
            : '请联系管理员配置采集。'}
        </div>
      : <ul className="recent-list">{query.data.items.map(source => {
        const url = sourcePath + '/' + source.id
        const age = source.last_success_age_us
        return <li key={source.id}>
          <a href={url} onClick={event => onNavigate(event, url)}>{source.name}</a>
          <SourceHealth health={source.health} />
          <div className="source-times">
            <span>最近成功 {utcTime(source.last_success_at_us)}</span>
            <span>下次采集 {source.enabled ? utcTime(source.next_collection_at_us) : '已停用'}</span>
          </div>
          {age != null && <SuccessAge key={source.last_success_at_us} ageUS={age} />}
          {source.enabled && source.last_error && <strong className="attention">{source.last_error.message}</strong>}
        </li>
      })}</ul>)}
  </section>
}
