import { Button } from 'antd'
import type { Access } from './ConnectionFields'

export function AuthorizationReadiness({ access, loading, onRefresh }: {
  access: Access; loading: boolean; onRefresh: () => void
}) {
  const missing = [!access.host_keys.length && '固定主机公钥', !access.client_keys.length && '客户端私钥'].filter(Boolean)
  if (!access.targets.length || !missing.length) return null
  return <div className="stage-note" role="status">
    <p>授权准备尚未完成。当前不可用项：{missing.join('、')}。</p>
    <p>请部署者补全授权目录中的相应密钥并核对读取权限，重启 API 后刷新连接授权选项。</p>
    <Button disabled={loading} loading={loading} onClick={onRefresh}>刷新连接授权选项</Button>
    <small>刷新保留当前表单和 JSON 输入；补全前不能保存新增或修改的连接。</small>
  </div>
}
