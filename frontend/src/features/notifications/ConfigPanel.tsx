import { Alert, Button, Checkbox, Descriptions, Input, Tag } from 'antd'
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
  const [editing, setEditing] = useState(false)
  const [clear, setClear] = useState(false)
  const [enabled, setEnabled] = useState(config.enabled)

  async function cancelEdit() {
    if (!pending && (!dirty || await confirm('放弃未保存的通知配置？', '放弃修改'))) reload()
  }

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (pending || changed || conflict || !dirty) return
    const fields = new FormData(event.currentTarget)
    const webhook = String(fields.get('webhook') ?? '').trim()
    const secret = String(fields.get('secret') ?? '').trim()
    if ((webhook || !config.configured) && !/^https:\/\/open\.feishu\.cn\/open-apis\/bot\/v2\/hook\/[\w-]{1,128}$/.test(webhook)) {
      setError('请从飞书群机器人设置中复制完整的 Webhook 地址。')
      event.currentTarget.querySelector<HTMLInputElement>('#notify-webhook')?.focus()
      return
    }
    const effects = [
      clear && '删除签名密钥后需要重新填写才能恢复。',
      enabled !== config.enabled && (enabled ? '高危和严重告警将发送到已配置的机器人。' : '将暂停投递，正在发送的消息仍可能送达。'),
      config.configured && webhook && '将更换接收通知的机器人。',
    ].filter(Boolean)
    if (effects.length && !await confirm(effects.join(' '), '保存通知配置', clear || !enabled)) return
    setPending('save')
    setError('')
    try {
      const body = { revision: config.revision, enabled, webhook, secret, clear_secret: clear }
      onSaved(await requestAPI<Config>('/notifications/config', jsonRequest('PUT', body), csrf))
    } catch (failure) {
      setError(errorMessage(failure))
      setConflict(failure instanceof ApiError && failure.status === 409)
    } finally { setPending(undefined) }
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
    <div className="section-heading">
      <h2 id="config-heading">{editing ? '编辑飞书机器人' : '飞书群机器人'}</h2>
      <Tag color={config.enabled ? 'success' : 'default'}>{config.enabled ? '已启用' : config.configured ? '已停用' : '未配置'}</Tag>
      {config.revision > 0 && <small>配置 v{config.revision}</small>}
    </div>
    {!config.key_available ? <Alert showIcon type="warning"
      title={config.revision ? '无法解密已有配置' : '首次配置需要服务端通知密钥'}
      description={config.revision
        ? '请恢复与数据卷配套的 NETSENTINEL_NOTIFICATION_KEY，沿用原启动方式重建 API 容器。请勿生成新密钥覆盖原值。'
        : <ol className="notify-setup">
          <li>在项目根目录运行 <code>.\notification-key.cmd</code>，Linux 或 macOS 运行 <code>sh deploy/notification-key.sh</code>。</li>
          <li>将输出的整行复制到根目录 .env 并单独备份。已有密钥请沿用原值。</li>
          <li>按原启动方式重新创建 API 容器，再点「重新读取配置」。</li>
        </ol>} /> :
      !editing ? <div className="business-form notify-form">
        {config.configured ? <Descriptions size="small" column={{ xs: 1, sm: 1, md: 2, xl: 3 }} items={[
          { key: 'hook', label: 'Webhook', children: config.webhook_masked ?? '已保存' },
          { key: 'secret', label: '签名密钥', children: config.secret_configured ? '已配置' : '未配置' },
          { key: 'scope', label: '自动通知', children: config.enabled ? '高危和严重告警' : '已暂停' },
        ]} /> : <p>服务端密钥已就绪。连接飞书群机器人后，可自动接收高危和严重告警。</p>}
        <div className="form-actions">
          <small>{config.enabled ? '测试消息将发到已保存的飞书群。' : config.configured ? '启用并保存后可发送测试消息。' : '请准备好群机器人的 Webhook 地址。'}</small>
          {config.enabled && <Button disabled={!!pending || conflict} loading={pending === 'test'} onClick={sendTest}>发送测试消息</Button>}
          <Button type="primary" disabled={!!pending || conflict} onClick={() => { setEditing(true); setError('') }}>{config.configured ? '编辑配置' : '配置机器人'}</Button>
        </div>
      </div> :
      <form data-unsaved={dirty} aria-labelledby="config-heading" className="business-form notify-form" autoComplete="off" method="post" onSubmit={submit}
        onKeyDown={event => { if (event.key === 'Escape' && !event.nativeEvent.isComposing) void cancelEdit() }}
        onChange={() => { onEdit(config); setDirty(true); if (!conflict) setError('') }}>
        <div className="notify-fields">
          <div className="field">
            <label htmlFor="notify-webhook">Webhook 地址{config.configured && '（已保存）'}</label>
            <Input.Password autoFocus id="notify-webhook" name="webhook" autoComplete="new-password" disabled={!!pending} required={!config.configured}
              placeholder={config.configured ? '留空沿用原机器人' : 'https://open.feishu.cn/open-apis/bot/v2/hook/…'} />
            <small>在飞书群设置中添加自定义机器人，复制 Webhook 地址。</small>
          </div>
          <div className="field">
            <label htmlFor="notify-secret">签名密钥{config.secret_configured ? '（已保存）' : '（可选）'}</label>
            <Input.Password id="notify-secret" name="secret" autoComplete="new-password" disabled={clear || !!pending}
              placeholder={clear ? '保存后删除' : config.secret_configured ? '留空沿用原签名密钥' : '机器人启用签名校验时填写'} />
            <small>使用飞书提供的签名密钥。请勿填入服务端通知密钥。</small>
            {config.secret_configured && <Checkbox checked={clear} disabled={!!pending} onChange={event => setClear(event.target.checked)}>保存时删除原签名密钥</Checkbox>}
          </div>
        </div>
        <Checkbox checked={enabled} disabled={!!pending} onChange={event => setEnabled(event.target.checked)}>启用高危和严重告警的自动通知</Checkbox>
        <div className="form-actions">
          <small>{config.configured ? '留空保留已保存的凭据。' : '启用并保存后可发送测试消息。'}</small>
          <Button disabled={!!pending} onClick={cancelEdit}>取消</Button>
          <Button htmlType="submit" type="primary" disabled={!!pending || changed || conflict || !dirty} loading={pending === 'save'}>保存通知配置</Button>
        </div>
      </form>}
    {changed && <Alert showIcon type="warning" title="通知配置已更新。已保留当前输入，放弃修改后可读取最新配置。" />}
    {error && <Alert showIcon type="error" title={error} />}
    {!dirty && (conflict || error || !config.key_available) && <Button type="text" disabled={!!pending} onClick={reload}>重新读取配置</Button>}
  </section>
}
