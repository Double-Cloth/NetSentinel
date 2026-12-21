import { Button, Input, Select } from 'antd'
import { useRef, useState } from 'react'
import { useConfirm } from '../../shared/ui/useConfirm'
import { normalizeAccess, type Access } from './ConnectionFields'
import { maxManifestBytes, type ManifestEntry } from './sourceManifest'

export function SourceJSON({ raw, entries, selected, error, invalid, access, onChange, onSelect }: {
  raw: string; entries: ManifestEntry[]; selected?: ManifestEntry; error: string; invalid: string; access?: Access
  onChange: (raw: string, replace?: boolean) => void; onSelect: (ref: string) => void
}) {
  access = normalizeAccess(access)
  const fileInput = useRef<HTMLInputElement>(null)
  const [fileError, setFileError] = useState('')
  const [touched, setTouched] = useState(false)
  const serverError = invalid.startsWith('/connection/') ? '请核对 ' + invalid.slice(12) + ' 的值及服务器授权。' : ''
  const warning = touched || !!serverError || !!fileError || !entries.length
  const confirm = useConfirm()

  async function open(file: File) {
    if (file.size > maxManifestBytes) return setFileError('文件超过 64 KiB，当前内容已保留。')
    try {
      const text = new TextDecoder('utf-8', { fatal: true }).decode(await file.arrayBuffer())
      if (raw.trim() && !await confirm('打开文件会替换编辑器中的全部条目，采集计划保持不变。', '打开并替换')) return
      setFileError('')
      setTouched(true)
      onChange(text, true)
    } catch { setFileError('无法读取文件，请选择 UTF-8 编码的 JSON 文件。') }
  }

  function download() {
    const link = document.createElement('a')
    link.href = URL.createObjectURL(new Blob([raw], { type: 'application/json' }))
    link.download = 'sources.json'
    link.click()
    window.setTimeout(() => URL.revokeObjectURL(link.href), 1000)
  }

  return <div className="source-connection source-json">
    <div className="field full">
      <div className="field-heading">
        <label htmlFor="source-json">sources.json</label>
        <div className="actions">
          <input hidden ref={fileInput} type="file" accept=".json,application/json" onChange={event => {
            const file = event.target.files?.[0]
            event.target.value = ''
            if (file) void open(file)
          }} />
          <Button type="link" onClick={() => fileInput.current?.click()}>打开文件</Button>
          <Button type="link" disabled={!entries.length} onClick={() => onChange(JSON.stringify(entries, null, 2))}>格式化</Button>
          <Button type="link" disabled={!!error} onClick={download}>下载清单</Button>
        </div>
      </div>
      <small id="source-json-help">粘贴或编辑 1–32 条配置，最多 64 KiB。密钥只填文件名。</small>
      <Input.TextArea id="source-json" rows={15} value={raw} required spellCheck={false} autoComplete="off"
        aria-describedby="source-json-help source-json-error" aria-invalid={(warning && !!error) || !!serverError || undefined}
        onChange={event => { setFileError(''); setTouched(true); onChange(event.target.value) }} />
      <small className={warning ? 'error-message' : 'muted'} id="source-json-error" aria-live="polite">{fileError || error || serverError}</small>
    </div>
    {entries.length > 1 && <div className="field full">
      <label htmlFor="source-entry">本次保存的条目</label>
      <Select id="source-entry" value={selected?.ref} placeholder="选择一条主机配置" aria-required onChange={onSelect}
        options={entries.map(entry => ({ value: entry.ref, label: entry.label + ' · ' + entry.ref }))} />
      <small>仅保存所选连接。要保留整份文件，请先下载清单。</small>
    </div>}
    <details className="full">
      <summary>字段说明与可用密钥</summary>
      <p><code>ref</code> 是清单内唯一标识，<code>label</code> 是显示名称。两者仅用于清单，采集使用计划中的主机名。</p>
      <p><code>address</code> 是 SFTP 地址，如 192.0.2.10:22。<code>user</code> 是远端只读账号。当前授权范围为 {access?.targets.join('、') || '未开放'}。</p>
      <p><code>log_path</code> 和 <code>generation_path</code> 分别是日志及代次文件的绝对路径，后者用于识别文件替换。</p>
      <p><code>host_key_file</code> 固定服务器身份。可用公钥有 {access?.host_keys.join('、') || '无'}。</p>
      <p><code>private_key_file</code> 用于登录只读账号。可用私钥有 {access?.client_keys.join('、') || '无'}。</p>
      <p><code>allow_generation_handoff</code> 默认 false，仅在支持 handoff-v1 轮转交接时设为 true。</p>
    </details>
  </div>
}
