import { Alert, Button, Checkbox, Descriptions, Input, Tag } from 'antd'
import { useConfirm } from '../../shared/ui/useConfirm'
import { useEffect, useState, type FormEvent } from 'react'
import { errorMessage, jsonRequest, requestAPI } from '../../shared/api/business'
import { ApiError } from '../../shared/api/client'
import { deliveryCommand, type Config, type Delivery } from './delivery'
import { reconcileNotificationEdit } from './notificationEdit'

const levels = { critical: '严重', high: '高危', medium: '中危', low: '低危' }
const kinds = { count: '次数统计', distinct: '去重统计', sequence: '事件序列' }

function labels(values: string[], names: Record<string, string>) {
  return values.map(value => names[value]).join('、')
}

function Credential({ name, saved, disabled, clear = false }: {
  name: 'webhook' | 'secret'
  saved: boolean
  disabled: boolean
  clear?: boolean
}) {
  const [replace, setReplace] = useState(false)
  const hook = name === 'webhook'
  const label = hook ? 'Webhook 地址' : '签名密钥'
  const id = 'notify-' + name
  return <>
    <label htmlFor={id}>{label}{!hook && !saved && '（可选）'}</label>
    <div className="notify-credential">
      {saved && !replace
        ? <Input id={id} readOnly value={clear ? '保存后删除' : '••••••••••••••••'} aria-label={label + (clear ? '待删除' : '已保存')} />
        : <Input.Password autoFocus={hook || replace} id={id} name={name} autoComplete="new-password"
          required={hook || saved} disabled={clear || disabled}
          placeholder={hook ? 'https://open.feishu.cn/open-apis/bot/v2/hook/…' : '填写飞书机器人签名密钥'} />}
      {saved && <Button disabled={clear || disabled} aria-label={(replace ? '沿用原' : '更换') + label}
        onClick={() => setReplace(!replace)}>{replace ? '沿用原值' : '更换'}</Button>}
    </div>
  </>
}

function Choices({ title, names, values, onChange, disabled }: {
  title: string
  names: Record<string, string>
  values: string[]
  onChange: (values: string[]) => void
  disabled: boolean
}) {
  return <div className="field" role="group" aria-label={title}>
    <strong>{title}</strong>
    <Checkbox.Group disabled={disabled} value={values} onChange={onChange}
      options={Object.entries(names).map(([value, label]) => ({ value, label }))} />
    {!values.length && <small role="alert">请至少选择一项{title}。</small>}
  </div>
}

interface Props {
  config: Config
  latestRevision: number
  onEdit: (config: Config) => void
  csrf: string
  reload: () => void
  onSaved: (value: Config) => void
  onQueued: (result: Delivery) => void
}

export function ConfigPanel({ config: initial, latestRevision, onEdit, csrf, reload, onSaved, onQueued }: Props) {
  const confirm = useConfirm()
  const [recovered, setRecovered] = useState<Config>()
  const config = recovered ?? initial
  const [test] = useState(deliveryCommand)
  const [pending, setPending] = useState<'save' | 'test' | 'read'>()
  const [error, setError] = useState('')
  const [conflict, setConflict] = useState(false)
  const [dirty, setDirty] = useState(false)
  const [editing, setEditing] = useState(false)
  const [clear, setClear] = useState(false)
  const [enabled, setEnabled] = useState(config.enabled)
  const [credentialReset, setCredentialReset] = useState(0)
  const [notice, setNotice] = useState('')
  const changed = latestRevision > config.revision
  const blocked = changed || conflict
  useEffect(() => {
    if (!blocked) return
    setCredentialReset(value => value + 1)
    setClear(false)
  }, [blocked])

  const [severities, setSeverities] = useState(config.severities)
  const [types, setTypes] = useState(config.detection_types)
  const incomplete = !severities.length || !types.length
  const scope = labels(severities, levels) + ' · ' + labels(types, kinds)

  async function recover() {
    if (pending) return
    // 固定父级编辑实例，读取新版本时不通过 remount 丢失当前选择。
    onEdit(initial)
    setPending('read'); setError(''); setNotice('')
    try {
      const latest = await requestAPI<Config>('/notifications/config')
      const selection = reconcileNotificationEdit(config, latest, { enabled, severities, detection_types: types })
      setEnabled(selection.enabled); setSeverities(selection.severities); setTypes(selection.detection_types)
      setRecovered(latest); setConflict(false)
      setNotice(`已读取最新配置 v${latest.revision}。保留已修改的非敏感选择，未修改字段采用服务器值，请核对机器人及通知范围后再保存。`)
    } catch (failure) { setError(errorMessage(failure)); setConflict(true) }
    finally { setPending(undefined) }
  }

  async function cancelEdit() {
    if (!pending && (!dirty || await confirm('放弃未保存的通知配置？', '放弃修改'))) reload()
  }

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (pending || changed || conflict || incomplete || !dirty) return
    const fields = new FormData(event.currentTarget)
    const webhook = String(fields.get('webhook') ?? '').trim()
    const secret = String(fields.get('secret') ?? '').trim()
    if (fields.has('secret') && config.secret_configured && !clear && !secret) {
      setError('请输入新签名密钥，或选择沿用原值。')
      return
    }
    if (fields.has('webhook') && !/^https:\/\/open\.feishu\.cn\/open-apis\/bot\/v2\/hook\/[\w-]{1,128}$/.test(webhook)) {
      setError('请从飞书群机器人设置中复制完整的 Webhook 地址。')
      event.currentTarget.querySelector<HTMLInputElement>('#notify-webhook')?.focus()
      return
    }
    const effects = [
      clear && '删除签名密钥后需要重新填写才能恢复。',
      enabled !== config.enabled && (enabled ? '将自动投递以下告警：' + scope : '将暂停投递，正在发送的消息仍可能送达。'),
      config.configured && webhook && '将更换接收通知的机器人。',
    ].filter(Boolean)
    if (effects.length && !await confirm(effects.join(' '), '保存通知配置', clear || !enabled)) return
    setPending('save')
    setError('')
    try {
      const body = { revision: config.revision, enabled, severities, detection_types: types, webhook, secret, clear_secret: clear }
      onSaved(await requestAPI<Config>('/notifications/config', jsonRequest('PUT', body), csrf))
    } catch (failure) {
      setError(errorMessage(failure))
      setConflict(failure instanceof ApiError && failure.status === 409)
    } finally { setPending(undefined) }
  }

  async function sendTest() {
    if (pending || blocked || !await confirm('将向已保存的机器人发送一条测试消息。', '发送测试消息', false)) return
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
          { key: 'scope', label: '自动通知', children: config.enabled ? scope : '已暂停' },
        ]} /> : <p>服务端密钥已就绪。连接飞书群机器人后，可按级别和检测类型接收新告警。</p>}
        <div className="form-actions">
          <small>{config.enabled ? '测试消息将发到已保存的飞书群。' : config.configured ? '启用并保存后可发送测试消息。' : '请准备好群机器人的 Webhook 地址。'}</small>
          {config.enabled && <Button disabled={!!pending || blocked} loading={pending === 'test'} onClick={sendTest}>发送测试消息</Button>}
          <Button type="primary" disabled={!!pending || blocked} onClick={() => { setEditing(true); setError('') }}>{config.configured ? '编辑配置' : '配置机器人'}</Button>
        </div>
      </div> :
      <form data-unsaved={dirty} aria-labelledby="config-heading" className="business-form notify-form" autoComplete="off" method="post" onSubmit={submit}
        onKeyDown={event => { if (event.key === 'Escape' && !event.nativeEvent.isComposing) void cancelEdit() }}
        onChange={() => { onEdit(config); setDirty(true); if (!conflict) setError('') }}>
        <div className="notify-fields">
          <div className="field">
            <Credential key={'webhook-' + credentialReset} name="webhook" saved={config.configured} disabled={!!pending || blocked} />
            <small>{config.configured ? '更换地址将改变接收通知的飞书群。' : '从群设置中的自定义机器人复制完整地址。'}</small>
          </div>
          <div className="field">
            <Credential key={'secret-' + credentialReset} name="secret" saved={config.secret_configured} disabled={!!pending || blocked} clear={clear} />
            {!config.secret_configured && <small>仅在机器人开启签名校验时填写。</small>}
            {config.secret_configured && <Checkbox checked={clear} disabled={!!pending || blocked} onChange={event => setClear(event.target.checked)}>保存时删除原签名密钥</Checkbox>}
          </div>
        </div>
        <Checkbox checked={enabled} disabled={!!pending} onChange={event => setEnabled(event.target.checked)}>启用飞书通知</Checkbox>
        <div className="notify-fields">
          <Choices title="告警级别" names={levels} values={severities} onChange={setSeverities} disabled={!!pending} />
          <Choices title="检测类型" names={kinds} values={types} onChange={setTypes} disabled={!!pending} />
        </div>
        <div className="form-actions">
          <small>启用后，仅自动投递同时符合所选级别和检测类型的新告警。</small>
          <Button disabled={!!pending} onClick={cancelEdit}>取消</Button>
          <Button htmlType="submit" type="primary" disabled={!!pending || changed || conflict || incomplete || !dirty} loading={pending === 'save'}>保存通知配置</Button>
        </div>
      </form>}
    {blocked && <Alert showIcon type="warning" title="通知配置存在版本冲突。非敏感选择已保留，未保存的机器人地址、签名密钥及删除密钥选择已清空。请读取最新配置再核对。" />}
    {notice && <Alert showIcon type="info" title={notice} description={<>当前机器人：{config.webhook_masked ?? '未配置'}；服务器通知范围：{labels(config.severities, levels)} · {labels(config.detection_types, kinds)}。</>} />}
    {(blocked || (dirty && !config.key_available)) && <Button disabled={!!pending} loading={pending === 'read'} onClick={() => void recover()}>读取最新配置并保留选择</Button>}
    {error && <Alert showIcon type="error" title={error} />}
    {!dirty && (conflict || error || !config.key_available) && <Button type="text" disabled={!!pending} onClick={reload}>重新读取配置</Button>}
  </section>
}
