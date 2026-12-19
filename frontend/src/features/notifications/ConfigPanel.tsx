import { Alert, Button, Checkbox, Input } from 'antd'
import { useConfirm } from '../../shared/ui/useConfirm'
import { useState, type FormEvent } from 'react'
import { errorMessage, jsonRequest, requestAPI } from '../../shared/api/business'
import { ApiError } from '../../shared/api/client'
import { deliveryCommand, type Config, type Delivery } from './delivery'

interface Props {
  config: Config
  changed: boolean
  onEdit: (config: Config) => void
  csrf: string
  reload: () => void
  onSaved: (value: Config) => void
  onQueued: (result: Delivery) => void
}

export function ConfigPanel({ config, changed, onEdit, csrf, reload, onSaved, onQueued }: Props) {
  const confirm = useConfirm()
  const [test] = useState(deliveryCommand)
  const [pending, setPending] = useState<'save' | 'test'>()
  const [error, setError] = useState('')
  const [conflict, setConflict] = useState(false)
  const [dirty, setDirty] = useState(false)
  const [credentialKey, setCredentialKey] = useState(0)
  const [clear, setClear] = useState(false)
  const [enabled, setEnabled] = useState(config.enabled)

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (pending || changed || conflict || !dirty) return
    const fields = new FormData(event.currentTarget)
    const effects = [
      clear && '删除签名密钥后需要重新填写才能恢复。',
      enabled !== config.enabled && (enabled ? '高危和严重告警将发送到已配置的机器人。' : '将暂停投递，正在发送的消息仍可能送达。'),
      config.configured && fields.get('webhook') && '将更换接收通知的机器人。',
    ].filter(Boolean)
    if (effects.length && !await confirm(effects.join(' '), '保存通知配置', clear || !enabled)) return
    setPending('save')
    setError('')
    try {
      const body = { revision: config.revision, enabled, webhook: fields.get('webhook'), secret: fields.get('secret') ?? '', clear_secret: clear }
      onSaved(await requestAPI<Config>('/notifications/config', jsonRequest('PUT', body), csrf))
    } catch (failure) {
      setError(errorMessage(failure) + ' 请重新填写本次修改的凭据。')
      setConflict(failure instanceof ApiError && failure.status === 409)
    } finally { setCredentialKey(value => value + 1); setPending(undefined) }
  }

  async function sendTest() {
    if (pending || !await confirm('将向已保存的机器人发送一条测试消息。', '发送测试消息', false)) return
    setPending('test')
    setError('')
    try {
      onQueued(await test('/notifications/test', { revision: config.revision }, csrf))
    } catch (failure) {
      setError(errorMessage(failure))
      setConflict(failure instanceof ApiError && failure.status === 409)
    } finally { setPending(undefined) }
  }

  return <section className="panel notification-panel" aria-labelledby="config-heading">
    <h2 id="config-heading">飞书机器人 · {config.enabled ? '已启用' : '已停用'} · v{config.revision}</h2>
    {!config.key_available ? <p>服务端通知密钥缺失或无法读取当前配置。请核对 NETSENTINEL_NOTIFICATION_KEY，恢复原密钥并重启服务后刷新。</p> : <>
      <form data-unsaved={dirty} aria-labelledby="config-heading" className="business-form" autoComplete="off" method="post" onSubmit={submit} onChange={() => { onEdit(config); setDirty(true) }}>
        <div className="field">
          <label htmlFor="notify-webhook">Webhook 地址（{config.configured ? '已配置，留空保留' : '启用时必填'}）</label>
          <Input.Password key={credentialKey} id="notify-webhook" name="webhook" autoComplete="new-password" disabled={!!pending} required={enabled && !config.configured} />
          <small>仅接受飞书官方 HTTPS 机器人地址。保存后不回显凭据。</small>
        </div>
        <div className="field">
          <label htmlFor="notify-secret">签名密钥（{config.secret_configured ? '已配置，留空保留' : '可选'}）</label>
          <Input.Password key={credentialKey} id="notify-secret" name="secret" autoComplete="new-password" disabled={clear || !!pending} />
        </div>
        {config.secret_configured && <Checkbox checked={clear} disabled={!!pending} onChange={event => setClear(event.target.checked)}>保存时删除原签名密钥</Checkbox>}
        <Checkbox checked={enabled} disabled={!!pending} onChange={event => setEnabled(event.target.checked)}>启用高危和严重告警的自动通知</Checkbox>
        <div className="form-actions">
          {config.enabled && <Button disabled={!!pending || conflict || dirty} onClick={sendTest}>{pending === 'test' ? '正在提交…' : '发送测试消息'}</Button>}
          <Button htmlType="submit" type="primary" disabled={!!pending || changed || conflict || !dirty}>{pending === 'save' ? '正在保存…' : '保存通知配置'}</Button>
        </div>
        {config.enabled && <small>测试会向已保存的机器人发送消息。修改后请先保存。停用后暂停投递，正在发送的消息仍可能送达。</small>}
      </form>
    </>}
    {changed && <Alert showIcon type="warning" title="通知配置已更新。已保留当前输入，重新读取后可编辑最新配置。" />}
    {error && <Alert showIcon type="error" title={error} />}
    {(conflict || error || dirty || !config.key_available) && <Button type="text" danger={dirty} disabled={!!pending} onClick={async () => { if (!dirty || await confirm('放弃未保存的通知配置并重新读取？', '放弃修改')) reload() }}>{dirty ? '放弃输入并重新读取配置' : '重新读取配置'}</Button>}
  </section>
}
