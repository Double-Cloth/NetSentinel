import type { Connection } from './ConnectionFields'

// 仅在管理员已获服务端授权的来源详情内使用，不请求或读取密钥内容。
export function ConnectionSummary({ connection }: { connection?: Connection }) {
  if (!connection) return <p>服务端未提供连接摘要；来源是否已授权，请以当前状态和采集记录为准。</p>
  return <div aria-label="连接配置摘要">
    <dl className="source-summary">
      <div><dt>SFTP 地址</dt><dd><code>{connection.address}</code></dd></div>
      <div><dt>只读账号</dt><dd>{connection.user}</dd></div>
      <div><dt>日志路径</dt><dd><code>{connection.log_path}</code></dd></div>
      <div><dt>代次路径</dt><dd><code>{connection.generation_path}</code></dd></div>
      <div><dt>固定公钥文件</dt><dd>{connection.host_key_file}</dd></div>
      <div><dt>客户端密钥文件</dt><dd>{connection.private_key_file}</dd></div>
    </dl>
    <p className="muted">这里只展示连接参数与密钥文件名。展开编辑区后才填写修改；收起会保留未保存输入。</p>
  </div>
}
