import { Alert, Button, Checkbox } from 'antd'
import { useEffect, useRef, useState, type FormEvent } from 'react'
import { ApiError } from '../../shared/api/client'
import { errorMessage, jsonRequest, requestAPI, useAPI } from '../../shared/api/business'
import type { Session } from '../../shared/api/session'
import { QueryState } from '../../shared/ui/QueryState'
import { useConfirm } from '../../shared/ui/useConfirm'

interface RegistrationSettings { require_approval: boolean; row_version: number }
interface Edit { baseline: RegistrationSettings; value: boolean }

export function RegistrationSettingsPanel({ session }: { session: Session }) {
  const confirm = useConfirm()
  const query = useAPI<RegistrationSettings>('/registration-settings')
  const [saved, setSaved] = useState<RegistrationSettings>()
  const latest = saved && saved.row_version > (query.data?.row_version ?? 0) ? saved : query.data
  const [editing, setEditing] = useState<Edit>()
  const current = editing?.baseline ?? latest
  const selected = editing?.value ?? latest?.require_approval ?? true
  const dirty = !!editing && selected !== editing.baseline.require_approval
  const [pending, setPending] = useState(false)
  const [conflict, setConflict] = useState(false)
  const [readAfter, setReadAfter] = useState<number>()
  const lastRead = useRef(0)
  if (query.readRevision !== undefined) lastRead.current = query.readRevision
  const changed = !!editing && !!latest && latest.row_version > editing.baseline.row_version
  const blocked = conflict || changed || readAfter !== undefined || query.loading || !!query.error || !query.data
  const [error, setError] = useState('')
  const [notice, setNotice] = useState('')

  useEffect(() => {
    // 旧快照或失败读取不能解除冲突；仅接受本次手动刷新之后的成功响应。
    if (readAfter === undefined || query.readRevision === undefined || query.readRevision <= readAfter || !query.data) return
    const value = query.data
    setEditing(previous => previous ? { baseline: value, value: previous.value } : undefined)
    setSaved(value); setConflict(false); setReadAfter(undefined); setError('')
    setNotice(`已读取最新审核设置：${value.require_approval ? '开启' : '关闭'}，版本 ${value.row_version}。已保留本次选择，请核对后保存。`)
  }, [readAfter, query.readRevision, query.data])

  function recover() {
    if (pending || query.loading) return
    setReadAfter(lastRead.current); setConflict(true); setError(''); setNotice('')
    query.reload()
  }

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (pending || blocked || !current) return
    if (!selected && current.require_approval && !await confirm('关闭审核后，新注册用户可直接登录。确定继续？', '关闭审核')) return
    setEditing(editing ?? { baseline: current, value: selected })
    setPending(true); setError(''); setNotice('')
    try {
      const value = await requestAPI<RegistrationSettings>('/registration-settings',
        jsonRequest('PATCH', { require_approval: selected, row_version: current.row_version }), session.csrf_token)
      setSaved(value); setEditing(undefined)
      setNotice(`注册审核已${value.require_approval ? '开启' : '关闭'}。`)
      query.reload()
    } catch (failure) {
      setError(errorMessage(failure))
      if (failure instanceof ApiError && failure.status === 409) setConflict(true)
    } finally { setPending(false) }
  }

  return <section className="panel" aria-labelledby="registration-settings-heading">
    <h2 id="registration-settings-heading">注册审核</h2>
    <QueryState {...query} />
    {current && <form data-unsaved={dirty} onSubmit={submit}>
      {latest && <p role="status">最近确认的审核设置：{latest.require_approval ? '开启' : '关闭'} · 版本 {latest.row_version}</p>}
      {(conflict || changed || readAfter !== undefined) && <Alert type="warning" showIcon title="审核设置存在版本冲突，选择已保留，请成功读取最新设置后再提交。"
        action={<Button disabled={pending || query.loading} onClick={recover}>读取最新设置并保留选择</Button>} />}
      <Checkbox id="registration-require-approval" name="require_approval" checked={selected}
        disabled={pending || query.loading} onChange={event => {
          setNotice('')
          setEditing(!conflict && readAfter === undefined && event.target.checked === latest?.require_approval
            ? undefined : { baseline: current, value: event.target.checked })
          if (!conflict) setError('')
        }}>新注册账号需要管理员审核后才能登录</Checkbox>
      <p className="muted">关闭后，访客选择的审计者或安全分析员账号将在注册时立即启用。已有待审核账号仍需逐一审核。</p>
      <Button htmlType="submit" loading={pending} disabled={blocked}>{pending ? '正在保存…' : '保存审核设置'}</Button>
      {error && <p className="error-message" role="alert">{error}</p>}
      {notice && <Alert showIcon type="info" title={notice} />}
    </form>}
  </section>
}
