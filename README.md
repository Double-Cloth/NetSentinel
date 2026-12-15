# NetSentinel

NetSentinel 是面向实验室、小型服务器和教学环境的日志分析平台。它定时拉取已授权的 Linux SSH 和 Nginx 日志，按批次运行规则，将命中结果送到 Web 工作台。值班人员可以从告警追到原始行，认领、备注、转派或关闭告警。重跑相同快照会保留原有处置记录。

[首次启动](#首次启动) · [以后每次启动](#以后每次启动) · [浏览器人工测试](#浏览器人工测试) · [本地开发](#本地启动) · [项目文档](#文档导航)

## Compose 启动

推荐使用 Docker Desktop 或 Docker Engine 和支持 `--wait` 的 Docker Compose 插件。启动 Docker，下载并解压[项目源码](https://github.com/Double-Cloth/NetSentinel)或克隆仓库。以下操作都在含 `compose.yml` 的项目根目录执行。使用容器时无需另装 Go、Node.js 或 SQLite。

### 首次启动

**第一步，构建并启动服务。** 默认只监听本机的 8088 端口。如端口已占用，先在根目录的 `.env` 中设置 `NETSENTINEL_WEB_PORT=8089`，之后用对应端口访问。

```sh
docker compose up --build -d --wait
docker compose ps -a
```

首次构建需下载镜像与依赖。看到 `migrate` 显示 `Exited (0)`、`api` 为 `healthy`、`web` 为 `Up` 即可继续。迁移服务完成后会正常退出。启动失败时可用 `docker compose logs --tail=60 migrate api web` 查看原因。

**第二步，初始化第一个管理员。** 仅空用户表执行一次。用户名为 `admin`，没有默认密码。按提示输入至少 12 个字符、最多 72 个 UTF-8 字节的密码。根据终端任选一组命令。

PowerShell 7.1 及以上版本使用以下命令。

```powershell
(Read-Host '首次管理员密码' -MaskInput) | docker compose exec -T api /app/server -init-admin admin
```

Bash 使用以下命令。

```bash
read -rsp '首次管理员密码 ' admin_password
printf '\n'
printf '%s\n' "$admin_password" | docker compose exec -T api /app/server -init-admin admin
unset admin_password
```

**第三步，登录工作台。** 打开 [http://127.0.0.1:8088](http://127.0.0.1:8088)，用 `admin` 和刚设置的密码登录。在「服务状态」确认 API 服务、SQLite 存储和运行目录均为「就绪」。新库还没有日志，可以先用下方的合成样例演练。

### 以后每次启动

在原项目目录使用相同配置，启动 Docker 后执行一条命令。

```sh
docker compose up -d --wait
```

打开[工作台](http://127.0.0.1:8088)，继续使用原账号。服务已运行时直接访问即可。无需重复初始化管理员。

- **停止服务**时执行 `docker compose down`。账号、数据集、原文和处置历史保存在 `netsentinel-data` 命名卷中。请勿加 `-v`，它会删除卷。
- **更新源码**时先停机并[备份数据卷](Documentation/Implementation/WP-18_离线数据卷备份恢复.md)，再执行 `docker compose up --build -d --wait`。启动后核对服务状态。另见[版本回滚](Documentation/Implementation/WP-18_版本回滚演练.md)。
- **已配置定时采集**时，启动、初始化和停止都要沿用原来的配置目录与 Compose 文件组合，见[接入授权日志源](#接入授权日志源)。

## 浏览器人工测试

请在隔离测试环境用管理员登录。演练会写入测试数据和处置记录，无需准备真实服务器、外部机器人或额外测试工具。

1. 进入「数据集」→「补录授权日志」，选择 `SSH RFC3339`，来源主机填 `lab-gateway`，选中 [01-shift-ssh.log](Documentation/Testing/manual/01-shift-ssh.log)，点「补录文件」。
2. 确认有效 9 行、异常 0 行、忽略 1 行。自动分析完成后，在「工作台」应看到 1 条 R-001 中危告警。
3. 点「查看证据」→「查看原始第 9 行」，核对日志里的账号 `ops`。返回详情，认领告警并追加备注。

[完整人工测试手册和三份日志](Documentation/Testing/manual/README.md)还包括重跑去重、异常行定位、课程站点 404 排查、规则沙箱、手机宽度和断网恢复，每一步都有预期结果。

## 接入授权日志源

默认部署可以直接补录文件。要定时拉取，请按[只读 SFTP 部署说明](Documentation/Implementation/v0.1.0_定时采集与发布验收.md#部署配置)准备授权清单和密钥，将 `NETSENTINEL_SOURCES_HOST_DIR` 指向仓库外的受控目录。将上述命令中的 `docker compose` 换为 `docker compose -f compose.yml -f deploy/compose.sources.yml`。

管理员在「系统设置」→「日志源与采集设置」选择授权来源、填写格式和采集间隔，先测试连接，再启用定时采集。新批次按来源匹配已启用的规则。首次部署默认启用 SSH 规则 R-001 v1。[其他规则样例](engine/testdata/rules/)可先在沙箱试跑，需发布并启用才会参与自动分析。

[飞书通知和投递恢复](Documentation/Implementation/WP-15_飞书通知与事务Outbox.md)为可选配置。使用 HTTPS 反向代理时，将 `NETSENTINEL_PUBLIC_ORIGIN` 设为浏览器实际使用的协议、主机和端口。勿提交密钥、会话、Webhook 地址、运行数据库或未脱敏日志。

## 本地启动

修改代码时可用 Go 1.27.4、Node.js 24 和 npm 直接启动。此模式默认使用 `backend/data/`，与容器数据卷相互独立。两个终端都从项目根目录开始。

**第一次开发启动**时，终端一进入后端目录并执行迁移。

```sh
cd backend
go mod download
go run ./cmd/server -migrate
```

仅空库需初始化管理员。PowerShell 7.1 及以上版本执行以下命令。使用 Bash 时，沿用上面的密码输入步骤，把管道右侧换成 `go run ./cmd/server -init-admin admin`。

```powershell
(Read-Host '首次管理员密码' -MaskInput) | go run ./cmd/server -init-admin admin
```

在同一终端执行 `go run ./cmd/server` 并保持运行。终端二启动前端。

```sh
cd frontend
npm ci
npm run dev
```

打开 [http://127.0.0.1:5173](http://127.0.0.1:5173)。Vite 将 `/api` 代理到 `127.0.0.1:8080`。停止时在两个终端分别按 Ctrl+C。

**以后开发启动**时，在 `backend/` 执行 `go run ./cmd/server`，在 `frontend/` 执行 `npm run dev`。如新增数据库迁移，先在后端执行 `go run ./cmd/server -migrate`。前端依赖更新后重新执行 `npm ci`。

## 文档导航

| 主题 | 入口 |
| --- | --- |
| 项目目标、团队与里程碑 | [项目章程](Documentation/Planning/项目章程.md) · [详细计划](Documentation/Planning/01_详细项目计划书.md) · [交付证据](Documentation/Delivery/README.md) |
| 需求与分析 | [SRS](Documentation/Requirements/SRS_v1.0.md) · [需求分析](Documentation/Requirements/需求分析规约_v1.md) · [追溯矩阵](Documentation/Requirements/追溯矩阵_v1.md) · [模型](models/README.md) |
| 系统设计 | [概要设计](Documentation/Design/概要设计规约_v1.md) · [数据库](Documentation/Design/数据库设计_v1.md) · [API 契约](Documentation/Design/API契约_v1.md) · [Web 设计](DESIGN.md) · [技术决策](Documentation/ADR/) |
| 功能实现 | [独立 Go 引擎](engine/) · [Go 服务与 SQLite](backend/) · [React 与 TypeScript](frontend/) · [部署](deploy/) |
| 测试与版本 | [人工演练](Documentation/Testing/manual/README.md) · [集成验收](Documentation/Testing/WP-17_v0.3集成验收.md) · [版本下载](https://github.com/Double-Cloth/NetSentinel/releases) |

## 开发验证

模块检查、依赖安装和 CI 要求见[贡献指南](CONTRIBUTING.md#ci-与本地验证)。人工演练使用真实 Web 操作，工程检查另行记录。

## 协作与发布

先建 [Issue](https://github.com/Double-Cloth/NetSentinel/issues)，纳入 [Project #4](https://github.com/users/Double-Cloth/projects/4)，再从功能分支提交 PR。通过 CI、解决讨论并取得其他成员的人工批准后合入 `main`。产品增量使用 `v0.1.0`、`v0.2.0`、`v0.3.0`，需求基线使用 `srs-v1.0.0`。候选需求与待评审材料见[规划目录](Documentation/Planning/)。
