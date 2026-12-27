# NetSentinel 部署与维护

[首次启动与管理员初始化](../README.md#首次启动) · [模拟主机](lab/README.md) · [工作台手册](../Documentation/工作台使用指南.md) · [文档目录](../Documentation/README.md)

## 发布附件自动部署

[部署验收工作流](../.github/workflows/release-deploy.yml)在正式产品 Release 发布后，把该版本部署到 GitHub 托管的临时 Ubuntu 服务器。新产品标签应包含该工作流。先将锁定清单合入默认分支，在发布草稿中备齐三个附件，再由负责人发布。清单与标签的源码提交、附件摘要、镜像摘要和平台必须一致。工作流禁止重新构建或拉取替代镜像，缺少清单或校验失败时停止。

每个任务只用本次运行的空卷和合成账号。v0.1 检查迁移、就绪、R-001 和原文，v0.2 增加三类规则和重跑，v0.3 再检查并发处置、审计与权限。退出时撤销本次部署，成功时保留 `deployment.json` 和 `smoke.json` 14 天。长期运行的工作台仍由部署者决定升级和回滚。

在 [Actions](https://github.com/Double-Cloth/NetSentinel/actions/workflows/release-deploy.yml) 选择默认分支和已发布版本可单独复验。推送工作流或两个发布核验脚本的改动时自动复验三个课程版本。手工复现见[附件与空卷验证](../Documentation/Implementation/WP-18_发布资产与干净环境验证.md)。

## 启动模式

从仓库根目录运行命令。Windows 启动 Docker Desktop 后可使用 [start.cmd](../start.cmd) 和 [stop.cmd](../stop.cmd)。脚本按当前源码构建。执行前用 `docker compose ls` 核对项目名，保持工作目录、配置与原部署一致。

| 场景 | 启动 | 停止 | 停止范围 |
| --- | --- | --- | --- |
| 沿用上次演练接入，否则启动常规工作台 | `.\start.cmd` | `.\stop.cmd` | 仅工作台。有演练挂载或标记时保留容器，否则移除容器 |
| 切回[常规工作台](../README.md#compose-启动) | `.\start.cmd project` | `.\stop.cmd project` | 移除工作台容器 |
| 仅运行 [lab-ssh](lab/README.md#启动与接入) | `.\start.cmd test` | `.\stop.cmd test` | 停止模拟项目，保留容器。`lab` 与 `test` 等效 |
| 工作台接入模拟主机 | `.\start.cmd all` | `.\stop.cmd all` | 停止两个项目，保留容器 |
| 挂载[授权采集](#授权采集)目录 | `.\start.cmd sources` | `.\stop.cmd sources` | 移除工作台容器 |

这些命令都保留命名卷。**同一个 Compose 项目的不同模式共用账号、原文和告警。** 模拟主机与真实来源使用不同的只读挂载，切换前停用相关采集并核对外部通知。常规启动不能代替 `sources`，使用真实来源时每次都要指定该模式。

## 授权采集

部署者为每个来源提供隔离的只读 SFTP 账号。客户端密钥仅用于该账号，服务器禁止命令执行、转发、写入及访问授权目录外的文件。通过独立渠道核对主机公钥后固定保存。连接目标使用字面 IP 和端口。

导出端提供两个不同的普通文件，用绝对路径指定。日志文件 `log_path` 在同一代次内只能追加。代次文件 `generation_path` 初始写入唯一标识，例如 `ssh-001`，由 1–64 个英文字母、数字、下划线或连字符组成，末尾允许一个 LF。换代前先确认导出端能按[交接步骤](../Documentation/ADR/013_受控日志轮转与跨代次回放.md#部署与交接步骤)封存旧文件，代次标识不得复用。

### 管理员表单

将已核验的单条 OpenSSH 主机公钥和未加密的专用客户端私钥放在仓库外同一只读目录。管理员可把其中可解析的密钥与授权范围内的任一目标组合，请勿混入个人或其他业务密钥。API 启动时读取普通文件，文件名最多 128 字节，单文件最多 64 KiB。

在 Compose 的 `.env` 中设置以下两项。直接运行 Go 时把第一项换为 `NETSENTINEL_SOURCES_DIR`，用进程环境变量传入。下列地址仅用于示例，按实际需要缩小范围。

```dotenv
NETSENTINEL_SOURCES_HOST_DIR=/srv/netsentinel/sources
NETSENTINEL_SOURCE_TARGETS=192.0.2.10:22,192.0.2.128/28:2222,[2001:db8::1]:22
```

每项都需指定端口，IPv6 地址或网段用方括号包住。`NETSENTINEL_SOURCE_TARGETS` 约束管理员通过表单或网页 JSON 保存的连接，保存和执行时均检查。未设置时手动配置不可用，已保存的手动连接也无法继续拉取。连接参数和文件引用保存在数据卷中，备份须限制访问。

### 兼容既有清单

服务器上的 `sources.json` 独立授权。缩小表单允许范围不会撤销已部署的清单条目，须单独核对。文件为 UTF-8 数组，最多 32 条、64 KiB。只用管理员表单时可省略文件或使用 `[]`。

启动前在受控副本中核对字段名大小写和每个授权目标。服务端拒绝顶层 `null`、未知字段及重复键，包括转义后重名的键。加载失败时保留原件，由部署人员核对并修正副本后重新挂载，禁止用空清单绕过已有来源授权。

以下为可选的清单结构示例，使用示例地址和文件名。

```json
[
  {
    "ref": "lab-ssh",
    "label": "实验室 SSH 日志",
    "address": "192.0.2.10:22",
    "user": "netsentinel_reader",
    "log_path": "/export/ssh.log",
    "generation_path": "/export/generation",
    "host_key_file": "lab-host.pub",
    "private_key_file": "lab-reader"
  }
]
```

`ref` 在清单内唯一，`label` 供识别条目。使用已部署条目时，在工作台选择「绑定授权条目」。

将 `sources.json` 放在上述专用目录中，清单引用同目录普通文件。Linux Compose 使用 UID/GID `10001`，为该身份开放目录遍历和文件读取即可。可使用属组 `10001`、目录模式 `0750`、私钥模式 `0640`。

### 启动和停止

首次启动或更改目标范围、挂载目录后，运行 `.\start.cmd sources` 或以下命令应用 Compose 配置。仅重启原容器不会更新环境变量。若只更新原目录内的密钥或清单，重启 API 即可。本地运行 Go 时用新的进程环境重新启动服务。

```sh
docker compose -f compose.yml -f deploy/compose.sources.yml up --build -d --wait
docker compose -f compose.yml -f deploy/compose.sources.yml ps -a
```

空库按[首次启动](../README.md#首次启动)初始化管理员，命令中的 `docker compose` 换成 `docker compose -f compose.yml -f deploy/compose.sources.yml`。随后[登记来源、测试并启用采集](../Documentation/工作台使用指南.md#接入授权日志源)。操作者退出后定时采集继续运行。

停止该模式时保持目录变量生效，执行以下命令。不要添加 `-v`。

```sh
docker compose -f compose.yml -f deploy/compose.sources.yml down
```

## 升级与回滚

1. 核对项目、镜像 ID、卷名与配置。先按[离线备份步骤](../Documentation/Implementation/WP-18_离线数据卷备份恢复.md)取得当前镜像，停止所有写入者，备份包含 SQLite 和原始文件的完整卷。另行保管卷外授权范围、只读密钥目录、清单和通知密钥。
2. 预留迁移时间与空间。[0016](../backend/migrations/0016_active_alerts.sql) 为待处置告警建立索引。[0017](../backend/migrations/0017_source_connection.sql) 保留原授权条目和断点，新增的表单配置存入 SQLite。
3. 更新源码后按原模式重新构建。核对 `migrate` 正常退出、`api` 健康、`web` 运行，再验证登录、来源状态及历史原文。构建失败时旧站点可能仍能访问。
4. 需要回滚时，用匹配的旧镜像和迁移前备份，在**隔离空卷**按[回滚演练](../Documentation/Implementation/WP-18_版本回滚演练.md)验证。旧版 API 会拒绝超出其迁移范围的数据库。保留现有工作卷。

## 告警调查 Agent

新版本需先应用 [0019 迁移](../backend/migrations/0019_investigations.sql)，即使关闭模型也需要该表。升级前按上节停写、备份和核对卷。保留原部署模式及其 Compose 覆盖文件。无需增加容器或安装宿主机依赖。

[悬浮助手](../Documentation/工作台使用指南.md#工作台助手)的本地技能和[内置 MCP](../Documentation/Design/API契约_v1.md#工作台助手与-mcp)在关闭模型时仍可使用。自由对话与证据调查共用下列模型配置。已有部署升级前请复核授权范围，启用后所有登录角色均可发送对话，模型会收到用户输入、最近四轮问答和查询摘要。仅在部署方允许发送这些内容和脱敏事件元数据后启用。

从 [0020 迁移](../backend/migrations/0020_agent_conversations.sql)起，工作台助手在 SQLite 保存各账号、各角色的对话，每个对话保留最近 30 轮，包括关闭模型时使用的本地查询。按[升级与回滚](#升级与回滚)先备份再迁移，旧页面内的临时对话无法自动导入。限制备份和数据库的读取权限。全量清除日志会同时删除所有账号的助手对话。

使用 [DeepSeek 官方接口](https://api-docs.deepseek.com/zh-cn/) 时，在权限受控且不提交的根目录 `.env` 内设置以下变量，单独填入服务端密钥。也可直接向 API 进程注入环境变量。不要把密钥写进镜像、前端、工单、命令历史或公开的 Compose 配置输出。

```dotenv
NETSENTINEL_AGENT_ENABLED=true
NETSENTINEL_AGENT_BASE_URL=https://api.deepseek.com
NETSENTINEL_AGENT_MODEL=deepseek-flash
NETSENTINEL_AGENT_API_KEY=
```

已有的 `https://api.deepseek.com/v1` 地址可以沿用。API 进程按主机名识别官方服务，使用[非思考模式](https://api-docs.deepseek.com/zh-cn/api/create-chat-completion/)，按顺序处理同一回复中的多项只读查询。其他兼容服务仍采用单工具调用，切换时一并更换地址、模型和对应凭据。

| 变量 | 用法 |
| --- | --- |
| `NETSENTINEL_AGENT_ENABLED` | 默认为 `false`，仅 `true` 开启 |
| `NETSENTINEL_AGENT_BASE_URL` | 可信 HTTPS 基础地址，包含服务所需版本路径。服务追加 `/chat/completions`。禁止重定向、用户信息和查询串，HTTP 仅限回环测试。容器的 localhost 指容器自身 |
| `NETSENTINEL_AGENT_MODEL` | 服务实际提供的模型名。需支持原生 `tools` 及 `tool_calls`。自由对话使用 `tool_choice=auto`，证据调查使用 `required`。其他兼容服务还需支持 `parallel_tool_calls=false` |
| `NETSENTINEL_AGENT_API_KEY` | 仅供 API 进程使用的 Bearer 密钥，缺失时禁止新调查 |

按原模式执行 `docker compose up --build -d --wait`，有覆盖文件时带上原 `-f` 参数。只变更模型变量也需要重建 API 容器以重新注入环境。若看到未启用、配置缺失或不支持工具，核对上述变量、TLS、容器网络和模型能力。不要为排障打印请求或凭据。可关闭后重建 API，仍可读取历史，原告警流程可独立使用。

在合成演练环境打开工作台助手，标题旁的 DeepSeek 只表示已配置。输入「有哪些高危告警需要跟进？」并发送，核对查询步骤和告警列表。直接点技能仅验证本地查询。遇到鉴权失败或余额不足时检查模型账户，遇到限流或超时可稍后重试，期间仍可直接点技能。

模型可见时间、行号、事件类型、同次调查内的实体别名和命中参数等。即使使用别名，时间与行为组合仍可能敏感。只允许经批准的服务和留存策略。详见[数据边界](../Documentation/ADR/018_告警调查Agent.md)。

## 飞书通知

1. **仅首次启用**时，在仓库根目录双击 [notification-key.cmd](../notification-key.cmd) 或运行 `.\notification-key.cmd`，复制结果后按任意键退出。Linux 和 macOS 安装 OpenSSL 后运行 `sh deploy/notification-key.sh`。脚本每次输出一行新的 `NETSENTINEL_NOTIFICATION_KEY=...`，不会写文件。
2. 将整行放入根目录 `.env` 并单独安全备份。不要提交或分享输出。**已有配置必须沿用原密钥**，更换会导致历史配置无法解密。直接运行 Go 时将该变量注入服务进程环境。
3. 沿用[原启动模式](#启动模式)重新构建并创建容器，仅重启不会更新密钥或镜像。进入「系统设置 → 飞书通知与投递记录」，从飞书群的自定义机器人复制 Webhook。仅在机器人启用签名校验时填写飞书提供的签名密钥。
4. 首次点「配置机器人」，已有配置点「编辑配置」。已保存的凭据以圆点显示，点「更换」才需重新输入。勾选「启用飞书通知」，选择告警级别和检测类型并保存，返回概览后发送测试消息。受理后查看投递状态。更换机器人后请重新试发，重投历史记录仍使用原配置。

[0018 迁移](../backend/migrations/0018_notification_scope.sql) 保留原有高危、严重和全部检测类型。只有同时满足两组选项的新告警才会自动投递。测试消息可核对范围。自动消息包含规则名称，请勿在规则名称中填写敏感信息。

旧版 API 镜像缺少根证书时可能显示 `NETWORK_ERROR`，请先重建镜像。若出现 `TLS_CERTIFICATE_ERROR`，检查 API 容器的根证书、系统时间和代理证书链。保留 HTTPS 证书校验。

## 配置与故障定位

| 配置项 | 生效位置与默认行为 |
| --- | --- |
| `NETSENTINEL_WEB_PORT` | Compose 的本机端口，默认 `8088` |
| `NETSENTINEL_ADDR`、`NETSENTINEL_DATA_DIR` | Go 进程默认 `127.0.0.1:8080`、`./data`。Compose 容器内固定为 `0.0.0.0:8080`、`/data` |
| `NETSENTINEL_PUBLIC_ORIGIN` | 精确到协议、主机和非默认端口，不带路径。HTTPS 代理使用浏览器实际来源，未配置时仅接受回环主机的写入来源 |
| `NETSENTINEL_SOURCES_HOST_DIR`、`NETSENTINEL_SOURCES_DIR` | 前者由[采集覆盖配置](compose.sources.yml)只读挂载，后者由 Go 进程读取。不启用时可继续补录 |
| `NETSENTINEL_SOURCE_TARGETS` | 逗号分隔的 SFTP 目标范围，如 `192.0.2.10:22,[2001:db8::/64]:2222`。未设置时仅支持旧清单和待授权登记 |
| `NETSENTINEL_NOTIFICATION_KEY` | 飞书配置加密密钥，按[密钥说明](../Documentation/Implementation/WP-15_飞书通知与事务Outbox.md)注入，独立于卷备份保存 |

根目录 `.env` 供 Compose 读取，参见[配置示例](../.env.example)。直接启动 Go 时通过进程环境传入配置。出现故障时先看 `docker compose ps -a` 和 `docker compose logs --tail=60 migrate api web`。登录后可在工作台区分存储、目录、日志源和投递状态。API 错误携带的请求标识对应服务端 `request_id`。排障时只分享脱敏信息。

若提示迁移缺项或摘要变化，请核对源码版本和卷名，保留原卷，切勿手工修改迁移记录。服务兼容第 0012 号迁移已核实的 Windows 换行版本。

若服务日志提示“采集失败记录未提交”，按尝试 ID 核对存储空间、权限与 SQLite 状态。修复存储后重启单个 API 实例，核对中断记录和最后断点，再按需重试。

读取遇到代次变化、截断或断点校验失败，先停用对应来源，等活动任务结束。核对[轮转交接要求](../Documentation/ADR/013_受控日志轮转与跨代次回放.md)，保留原日志和断点。不要通过删除主机来重试采集。

## 启动前环境自检

在仓库根目录执行 `python3 deploy/check_environment.py --mode local`，检查两个 module 的 Go 版本、Node.js、npm 及前端直接依赖是否符合锁文件。选择容器部署时执行 `python3 deploy/check_environment.py --mode compose`，只检查 Docker 服务和 Compose 的 `--wait` 支持，无需宿主机 Go/Node.js。

加 `--json` 可输出结构化结果。缺失或不符合要求时返回非零状态；前端依赖异常请在 `frontend/` 执行 `npm ci`，不要用更新依赖版本代替恢复锁定安装。该命令不会安装软件、迁移数据库或读取授权目录与凭据。
