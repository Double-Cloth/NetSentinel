import { Alert, Button, Empty, Input, Modal } from 'antd'
import { useRef, useState } from 'react'
import { errorMessage, jsonRequest, notifyLogPurge, requestAPI, useAPI } from '../../shared/api/business'
import type { Session } from '../../shared/api/session'
import { QueryState, RefreshButton } from '../../shared/ui/QueryState'

const labels = {
  datasets: '数据集', lines: '原始日志行', attempts: '采集与测试记录', tasks: '分析任务',
  sandboxes: '沙箱试跑', alerts: '告警', investigations: 'Agent 调查', conversations: '助手对话', actions: '处置记录', deliveries: '告警投递',
}
type Scope = Record<keyof typeof labels, number> & { revision: string }
type Result = Scope & { cleanup_pending: boolean }
const path = '/datasets/purge'
const phrase = '清除全部日志'

const counts = Object.keys(labels) as (keyof typeof labels)[]

function describe(scope: Scope) {
  return counts.filter(key => scope[key] > 0).map(key => labels[key] + ' × ' + scope[key].toLocaleString('zh-CN')).join('、')
}

export function LogDataPanel({ session }: { session: Session }) {
  const query = useAPI<Scope>(path)
  const scope = query.data
  const [reviewed, setReviewed] = useState<Scope>()
  const changed = !!reviewed && (reviewed.revision !== scope?.revision || !!query.error)
  const [confirmation, setConfirmation] = useState('')
  const [pending, setPending] = useState(false)
  const [error, setError] = useState('')
  const [result, setResult] = useState<Result>()
  const cancel = useRef<HTMLButtonElement>(null)

  function close() {
    setReviewed(undefined)
    setConfirmation('')
  }

  async function purge() {
    if (!reviewed || changed || pending || confirmation !== phrase) return
    setPending(true)
    try {
      setResult(await requestAPI<Result>(path, jsonRequest('POST', { revision: reviewed.revision, confirmation }), session.csrf_token))
      notifyLogPurge()
    } catch (failure) {
      setError(errorMessage(failure))
    } finally {
      close()
      setPending(false)
      query.reload()
    }
  }

  return <section className="panel" aria-labelledby="purge-heading">
    <div className="section-heading">
      <h2 id="purge-heading">平台日志清除范围</h2>
      <RefreshButton loading={query.loading} disabled={pending} onClick={() => {
        setError('')
        setResult(undefined)
        query.reload()
      }}>刷新范围</RefreshButton>
    </div>
    {error && <Alert className="query-error" showIcon type="error" title={error} />}
    {result && <Alert className="query-error" showIcon type={result.cleanup_pending ? 'warning' : 'success'}
      title={`已清除 ${describe(result)}。`}
      description={result.cleanup_pending ? '部分本地原文清理尚未确认，请检查存储权限并重启 API，核验原文清理结果。' : undefined} />}
    <QueryState {...query} />
    {scope && (counts.every(key => scope[key] === 0)
      ? <Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description="当前没有可清除的日志数据" />
      : <>
        <dl className="purge-scope">
          {counts.map(key =>
            <div key={key}><dt>{labels[key]}</dt><dd>{scope[key].toLocaleString('zh-CN')}</dd></div>)}
        </dl>
        <p>清除所有来源的采集和补录数据、原文、解析事件、分析任务、告警证据、调查记录及所有账号的助手对话，包括已从列表删除的数据集与任务。待发送的告警通知将取消。</p>
        <p><strong>不会修改源服务器上的日志。</strong>平台保留账号、规则、审计记录、通知配置和日志源主机。已启用的采集会从原断点继续。</p>
        <div className="management-actions">
          <span>此操作无法撤销。需要留存数据时，请先备份。</span>
          <Button danger disabled={!!query.error} onClick={() => {
            setError('')
            setResult(undefined)
            setReviewed(scope)
          }}>清除全部日志</Button>
        </div>
      </>)}
    <Modal title="确认清除平台内的全部日志？" open={!!reviewed} onCancel={close}
      mask={{ closable: false }} closable={false} keyboard={!pending}
      afterOpenChange={visible => { if (visible) cancel.current?.focus() }}
      footer={<>
        <Button ref={cancel} disabled={pending} onClick={close}>取消</Button>
        <Button type="primary" danger loading={pending} disabled={changed || confirmation !== phrase || pending} onClick={purge}>永久清除</Button>
      </>}>
      {changed && <Alert type="warning" showIcon title="清除范围已变化或无法确认，请取消后重新核对。" />}
      {reviewed && <p>将永久删除 {describe(reviewed)}。源服务器日志和采集断点将保留。</p>}
      <div className="field">
        <label htmlFor="purge-confirmation">请输入“{phrase}”确认</label>
        <Input id="purge-confirmation" autoComplete="off" disabled={pending} value={confirmation} onChange={event => setConfirmation(event.target.value)} />
      </div>
    </Modal>
  </section>
}
