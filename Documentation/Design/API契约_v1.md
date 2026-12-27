# NetSentinel HTTP API 契约 v1

第 14 周 · WP-04 / D04 · [任务 #111](https://github.com/Double-Cloth/NetSentinel/issues/111) · [概要设计](概要设计规约_v1.md) · [评审记录](第14周设计评审.md)

2026-12-15 评审稿按 `c63a54b` 和 [#129](https://github.com/Double-Cloth/NetSentinel/issues/129) 核对[路由分派](../../backend/internal/api/server.go)、服务类型及测试。第 16 周按主线 `0bad3d6` 复核[飞书范围](https://github.com/Double-Cloth/NetSentinel/pull/217)和[时间筛选](https://github.com/Double-Cloth/NetSentinel/pull/219)。表内列出可调用的方法与路径，响应栏描述 `data` 内部。产品发布版本、接口前缀和引擎语义版本分别维护。[规划稿第 6 节](../Planning/04_前后端与数据实现设计.md)中的补录预览、导入重试和独立错误列表尚未提供。读取补录诊断使用行列表的 `classification=error`。

## 调用约定

- 表中“公开”无需会话，“全部”包含 `admin`、`analyst`、`auditor`，“管理”仅 `admin`，“分析”包含 `admin` 与 `analyst`。对象级限制另列。服务端按有效会话和实际权限判断。
- 路径中的 `{id}` 取对应资源标识，按单个路径段编码。GET、HEAD 无正文。除补录和注销外，写请求使用 `application/json` 和单个 UTF-8 对象。请求外层拒绝顶层 `null`、重复键、未知或大小写不匹配的字段。规则内容另由编译器校验。普通 JSON 上限 8 KiB，登录、规则和任务创建接口另列。ID 为字符串，规则发布版本、对象版本、计数和偏移量为整数，解析器版本和引擎语义版本为字符串，开关为布尔值。时间戳 `*_us` 是 UTC Unix 微秒整数，起止查询包含两端，起点不得晚于终点。
- 已登录请求携带单账号或按账号区分的会话 Cookie，有效期 8 小时，`HttpOnly`、`SameSite=Lax`、路径 `/`。写请求带匹配的单一 `Origin`，已登录的写操作另带唯一的 `X-CSRF-Token`（重复返回 403），值取登录或会话查询的 `csrf_token`。登录校验来源和凭据，无需 CSRF 令牌。注册使用单独的令牌。部署时优先匹配 `NETSENTINEL_PUBLIC_ORIGIN`，未配置时仅接受本机回环来源。HTTPS 来源下设置 `Secure`。
- 表中标“需键”的操作必须发送单个 `Idempotency-Key`，值为 8–128 位 ASCII 字母、数字、下划线或短横线，日志源上限 64 位。对同一操作者的同一操作，超时后用原键和原参数重试可取回原记录，状态可能已推进。在幂等记录有效期内，同一键下的规范化请求摘要不同会触发 409。手动任务仅调整规则排列顺序不改变摘要，沙箱任务过期后原键可能创建新任务。新意图使用新键。并发更新另校验版本，遇到冲突先读取最新对象并核对输入。
- 成功响应默认为 200，JSON 包含 `data` 和 `request_id`，错误时用 `error` 取代 `data`。同一标识出现在 `X-Request-ID` 响应头，缓存策略为 `no-store`。HEAD 与 204 无正文。可选字段可能省略，部分字段尚无值时返回 `null`。202 表示已受理，仍需查询业务状态。
- 列表 `q` 最多 256 字节，去除首尾空白，名称与规则 ID 按字面子串匹配，ASCII 不分大小写，其他 ID 精确匹配。时间范围含两端。数据集与任务列表和详情提供 `display_name,row_version`。显示名称最多 80 个字符，空字符串恢复默认显示。列表批量操作按对象分别提交，版本冲突返回 409，每个成功写入单独审计。
- 表中标“分页”的接口接受 `limit`（1–100，默认 25，数据集相关默认 50）和 `offset`（0–1000000，默认 0），返回 `{items,limit,offset,has_more}`。每个查询参数至多一次，只传表列筛选项。分页查询中的非法转义、无效 UTF-8、重复键和未知筛选项返回 422。无筛选参数的来源选项、详情、通知配置、审核设置和写命令也拒绝额外条件。下一页取原偏移量加返回条数。动态列表可能变化，详情按 ID 定位。

| HTTP 状态 | 典型错误与客户端处理 |
| --- | --- |
| 401 | `AUTH_REQUIRED` 重新登录，`INVALID_CREDENTIALS` 核对凭据 |
| 403 | `PERMISSION_DENIED` 核对角色或对象权限，`ORIGIN_DENIED` 核对来源，`CSRF_INVALID` 刷新相应令牌 |
| 404 / 405 | `NOT_FOUND` 检查路径与对象可见性，`METHOD_NOT_ALLOWED` 读取 `Allow` |
| 409 | 版本、状态、完整性或幂等冲突，按具体 `error.code` 处理 |
| 413 / 415 / 422 | 补录超限、登录媒体类型错误或参数错误。部分 422 提供 `error.details[]`，每项含 `path` 和 `message`。补录解析配置错误沿用解析器路径（如 `/source_host`、`/timezone`）定位字段，错误码保持不变 |
| 429 | 读取 `Retry-After`，登录与注册限流为 60 秒，队列已满或服务忙为 5 秒 |
| 500 / 501 / 503 | 保留请求标识排查。部分未支持的分析写操作返回 `NOT_IMPLEMENTED`。服务暂不可用时检查就绪性 |

## 健康、身份与审计

| 方法与路径 | 权限 | 请求与成功结果 |
| --- | --- | --- |
| `GET /api/v1/health/live` | 公开 | 返回 `status=ok` |
| `HEAD /api/v1/health/live` | 公开 | 检查存活状态码 |
| `GET /api/v1/changes` | 全部，需 `metrics.read` | 返回随机变更标识 `{revision}`。可选唯一参数 `since`（非空，最多 64 字节）。缺省或不同立即返回，相同则等待变化或最多 8 秒。标识仅提示客户端重新按权限读取，不代表对象版本，也不承诺逐次通知。 |
| `GET /api/v1/health/ready` | 公开 | 返回 `status,checks,engine_semantics_version`。检查项为 `api,database,directory`，未就绪时 503 仍返回 `data`，失败项值为 `unavailable` |
| `HEAD /api/v1/health/ready` | 公开 | 同一就绪检查，200 或 503 |
| `POST /api/v1/auth/login` | 公开 | `username,password`，上限 4 KiB。设置会话 Cookie，返回会话 |
| `GET /api/v1/auth/accounts` | 全部 | 根据请求中有效的会话 Cookie 返回当前浏览器已登录的账号数组，每项含 `id,username,role`。无有效会话返回 401，不返回令牌 |
| `GET /api/v1/auth/me` | 全部 | 返回会话，含 `user{id,username,role}`、`permissions[]`、`csrf_token` |
| `POST /api/v1/auth/logout` | 全部 | 无需正文，撤销会话并清除 Cookie，204 |
| `GET /api/v1/auth/registration-token` | 公开 | 返回 `csrf_token`，同时设置仅限注册路径的 `netsentinel_registration` Cookie，`HttpOnly`、`SameSite=Strict`，有效 15 分钟 |
| `POST /api/v1/auth/register` | 公开 | 注册 Cookie 与 `X-CSRF-Token` 配对，提交 `username,password,role`。仅可选 `analyst` 或 `auditor`。202 返回 `status=pending`，免审核时 201 返回 `status=active`，仍需登录。重名返回 409 `USERNAME_TAKEN`，没有已启用的管理员时返回 503 `REGISTRATION_UNAVAILABLE` |
| `GET /api/v1/registration-settings` | 管理 | 返回 `require_approval,row_version`，默认需要审核 |
| `PATCH /api/v1/registration-settings` | 管理 | 提交 `require_approval,row_version`，返回新设置。关闭审核只影响新申请 |
| `GET /api/v1/users` | 管理 | 账号分页，待审核优先。支持 `q`（用户名或 ID）、`role` 和 `status=pending/disabled/enabled` |
| `POST /api/v1/users` | 管理 | `username,password,role`，201 返回已启用账号，三种角色均可创建 |
| `PATCH /api/v1/users/{id}` | 管理 | `row_version` 和 `enabled,role,password` 中至少一项，返回更新后的账号。传 `enabled=true` 审批，待审核时不可改角色 |
| `GET /api/v1/audit-logs` | 全部 | 分页，可按 `actor_id,action,object_type,object_id,from_us,to_us` 筛选，返回 `id,actor_id,actor_username,action,object_type,object_id,request_id,change,result,created_at_us`，按创建时间倒序 |

账号返回 `id,username,role,enabled,registration_pending,row_version,created_at_us`。用户名为 3–32 位小写英文字母、数字或下划线，新密码至少 12 字符且 UTF-8 最多 72 字节。角色或启用状态变化、重置密码都会撤销目标账号的会话。过期版本返回 409 `VERSION_CONFLICT`，停用或降级最后一个启用的管理员返回 409 `LAST_ADMIN_REQUIRED`。

### 多账号会话

- 旧客户端不传 `X-NetSentinel-Account` 时，登录、会话查询、业务请求和退出仍使用 `netsentinel_session`。
- Web 登录发送 `X-NetSentinel-Account: new`。成功后设置 `netsentinel_session_<用户 ID>`，只轮换当前浏览器该账号的旧会话。已有 8 个有效账号时新增登录返回 409 `ACCOUNT_LIMIT`。登录失败不影响已有会话。
- 切换账号时，向 `GET /api/v1/auth/me` 发送 `X-NetSentinel-Account: <用户 ID>`。后续业务请求和退出均带同一标识。服务端核对会话归属，兼容属于同一用户的旧 Cookie。标识重复、所选 Cookie 重复、身份不符或会话已失效返回 401，不会改用其他账号。写入只接受所选会话的 CSRF 令牌。
- 列表与切换不延长有效期。退出仅清除所选会话。账号停用、角色变化和重置密码仍撤销目标用户的所有会话。部署先更新 API，再更新 Web。

### 会话权限与按钮

后端按[角色权限清单](../../backend/internal/auth/role.go)生成会话，逐个业务接口检查权限，前端用同名权限控制入口。告警归属、任务状态、版本与幂等要求仍按各接口校验。部署时先更新 API 再更新 Web，新 Web 缺少对应权限时隐藏该操作。

| 适用角色 | 权限 |
| --- | --- |
| 全部 | `auth.me`、`auth.logout`、`metrics.read`、`datasets.read`、`sources.read`、`rules.read`、`tasks.read`、`alerts.read`、`audit.read`、`notifications.read` |
| 分析 | `tasks.create`、`tasks.rerun`、`rules.validate`、`rules.sandbox`、`alerts.claim`、`alerts.act` |
| 管理 | `users.manage`、`datasets.import`、`datasets.edit`、`datasets.delete`、`datasets.purge`、`tasks.edit`、`tasks.delete`、`alerts.assign` |
| 管理 | `sources.manage`、`sources.test`、`sources.retry`、`sources.delete`、`notifications.manage`、`notifications.retry` |
| 管理 | `rules.draft`、`rules.draft.delete`、`rules.publish`、`rules.hosts`、`rules.enable`、`rules.delete` |

管理员会话保留 `tasks.manage` 兼容旧客户端。审计按创建时间倒序，同一微秒按 ID 升序。前端在当前页内按浏览器本地创建日期分隔[审计记录](../../frontend/src/features/audit/AuditPanel.tsx)和[分析任务](../../frontend/src/features/analysis/TasksPanel.tsx)，同一天的记录可能跨页。

## 授权日志源与采集

格式 `format` 支持 `ssh_rfc3339`、`ssh_rfc3164`、`nginx_combined` 和 `nginx_json_v1`。仅 `ssh_rfc3164` 需要 `year`（1–9999）和 `timezone`（例如 `Asia/Shanghai` 或 `+08:00`），其余格式省略这两项。补录与采集共用此约束。

来源配置包含 `name,format,interval_seconds,enabled` 和适用的年份、时区。`name` 用作来源主机，非空、无首尾空白及控制字符，最多 128 字节。周期为 30–3600 秒，建议显式传入 `enabled`，缺省为 `false`。

| 方法与路径 | 权限 | 请求与成功结果 |
| --- | --- | --- |
| `GET /api/v1/log-sources/options` | 管理 | 返回未绑定的部署条目数组，每项仅含 `source_ref,label` |
| `GET /api/v1/log-sources/connection-options` | 管理 | 返回授权范围 `targets`、主机公钥文件名 `host_keys`、客户端密钥文件名 `client_keys`，均为数组，未开放时为空 |
| `POST /api/v1/log-sources` | 管理，需键 | 来源配置可附 `connection` 或 `source_ref`，两者都不提供时仅允许 `enabled=false`，此时登记待授权主机，201 返回来源。同一授权条目重复绑定返回 409 `SOURCE_ALREADY_BOUND` |
| `GET /api/v1/log-sources` | 全部 | 来源分页，支持 `q`（主机名或 ID）、`format,health`，默认按名称、ID 排序。`order=attention` 在分页前优先显示失败、积压、未采集、正常、已停用的来源，同组沿用默认排序 |
| `GET /api/v1/log-sources/{id}` | 全部 | 返回单个来源及其断点。仅管理员在开放手动配置时可见可解析的 `connection`。已删除的主机仅供查阅历史，不返回连接 |
| `DELETE /api/v1/log-sources/{id}` | 管理 | JSON 提交 `row_version`。停止调度并释放授权，保留历史。成功返回 200 和 `{deleted:true}`，重复删除不重复审计。未知来源返回 404，版本冲突或存在排队、运行中的尝试返回 409 `VERSION_CONFLICT` 或 `SOURCE_BUSY` |
| `PATCH /api/v1/log-sources/{id}` | 管理 | 提交 `row_version` 及完整来源配置，返回新版本的来源，待授权主机可用 `source_ref` 一次性绑定未占用的授权条目，也可提交完整 `connection` 修改连接。省略连接字段沿用原配置。过期版本返回 409 `VERSION_CONFLICT` |
| `POST /api/v1/log-sources/{id}/test` | 管理，需键 | `row_version`，202 返回 `attempt_id`，停用时也可测试。最多检查 256 KiB、100 行，不推进断点 |
| `POST /api/v1/log-sources/{id}/retry` | 管理，需键 | `row_version`，202 返回 `attempt_id`。停用返回 409 `SOURCE_DISABLED`，已有活动尝试返回 409 `SOURCE_BUSY` |
| `GET /api/v1/log-sources/{id}/attempts` | 全部 | 采集尝试分页，按创建时间倒序，支持 `kind,status,from_us,to_us` |
| `GET /api/v1/log-sources/{id}/attempts/{attempt_id}` | 全部 | 读取该来源下的尝试。仅管理员可在测试完成后 10 分钟内读取可选 `preview[]`，每项含 `line_no,status` 和可选 `code` |

`connection` 包含 `address`（字面 IP 和端口，IPv6 用方括号）、`user`（至多 64 字节）、`log_path,generation_path`（不同的规范绝对文件路径，分别至多 1024 字节）、`host_key_file,private_key_file`（从选项选择文件名）和可选的 `allow_generation_handoff`（默认关闭）。仅使用[部署授权范围](../../deploy/README.md#管理员表单)。不接受密钥内容。校验失败返回 422 和字段路径。列表、写入响应和审计不包含连接参数。

相同目标、账号和路径组合不允许重复绑定。排队或运行中不能改连接（409 `SOURCE_BUSY`）。已有代次时改变地址、账号或任一路径返回 409 `SOURCE_REPLACE_REQUIRED`。用户确认后按原版本再次 PATCH，附 `replace_source=true,enabled=false`。同一事务归档原来源并创建独立来源，200 返回新 ID、版本 1 和空断点。原来源保留历史。仅修改密钥引用或轮转开关可沿用断点。

来源在配置之外返回 `id,row_version,health,last_success_at_us,next_collection_at_us,last_error,next_offset,next_line` 及可选 `generation`。`last_success_age_us` 是服务端查询时刻距上次采集成功的微秒数，无成功记录或时钟倒退时为 `null`。`health` 取 `pending,disabled,failed,backlogged,uncollected,healthy`。已删除来源仅在详情中返回 `deleted` 状态，从列表中排除，更新和发起新测试、重试均返回 404。再次添加使用新 ID 和独立断点。待授权主机（`pending`）不能启用，测试和重试返回 409 `SOURCE_PENDING`。尝试有 `id,source_id,source_row_version,kind,status,created_at_us,finished_at_us,batch_id,consumed_bytes,valid_lines,ignored_lines,error_lines,error`。`kind` 取 `scheduled,retry,test`，`status` 取 `queued,running,succeeded,failed`。`batch_id` 可为 `null`，例如测试或暂无完整新行。非空的 `last_error` 或 `error` 含 `code,phase,message`。管理员表单或部署清单可逐源开启[受控交接](../ADR/013_受控日志轮转与跨代次回放.md)。交接声明无效或未获启用时返回 `SOURCE_GENERATION_INVALID`，前代、长度、锚点或历史代次冲突返回 `SOURCE_HANDOFF_MISMATCH`。遇到代次变化或断点不匹配时，先按[采集与恢复说明](../Implementation/v0.1.0_定时采集与发布验收.md)核对来源。

## 数据集与原始证据

| 方法与路径 | 权限 | 请求与成功结果 |
| --- | --- | --- |
| `POST /api/v1/datasets` | 管理 | `multipart/form-data`，严格各一份 `config` 和 `file`。201 返回 `{dataset,reused:false}`，相同输入返回 200 和 `reused:true` |
| `GET /api/v1/datasets` | 全部 | 数据集分页，支持 `source`（`ssh` 或 `nginx`）及 `log_source_id,q,status,origin,from_us,to_us`。`q` 查显示名称、主机名或 ID，`origin` 取 `manual,automatic`，时间按创建时间 |
| `GET /api/v1/datasets/purge` | 管理 | `datasets.purge`，无查询参数。返回全部来源的 `datasets,lines,attempts,tasks,sandboxes,alerts,investigations,conversations,actions,deliveries` 数量与当前管理员的 `revision`，包含已逻辑删除的输入和所有账号的对话 |
| `POST /api/v1/datasets/purge` | 管理 | `datasets.purge`，无查询参数。JSON 提交预览中的 `revision` 和 `confirmation`（固定为 `清除全部日志`）。200 返回清除数量、原 `revision` 和 `cleanup_pending`，服务端记录 `dataset.purge` 审计 |
| `GET /api/v1/datasets/{id}` | 全部 | 返回单个数据集及可选的采集批次信息。已删除时附带 `deleted:true`，历史详情、事件和原文仍可查阅 |
| `PATCH /api/v1/datasets/{id}` | 管理 | `datasets.edit`，提交 `display_name,row_version`，返回名称和新版本。初始版本 0，名称独立于不可变输入 |
| `DELETE /api/v1/datasets/{id}` | 管理 | `datasets.delete`，无参数及请求体。逻辑删除返回 200 和 `{deleted:true}`，重复操作不重复审计，未知 ID 返回 404。列表和数据集统计排除删除项，禁止新复核和沙箱，保留历史重跑及采集回放。同一输入再次补录返回 409 `DATASET_DELETED` |
| `GET /api/v1/datasets/{id}/events` | 全部 | 事件分页，按 `event_index` 升序，可按 `source,src_ip,username,from_us,to_us` 筛选，时间基于事件发生时间 |
| `GET /api/v1/datasets/{id}/lines` | 全部 | 原行元数据分页，按行号升序。`classification` 取 `event,error,ignored`，返回 `line_no,byte_offset,byte_length,raw_hash,classification` 和可选诊断 `code` |
| `GET /api/v1/datasets/{id}/lines/{line_no}` | 全部 | 正整数行号，返回原行元数据及 `text`。大小或摘要不符返回 409 `RAW_INTEGRITY_FAILED` |

[全量清除](../工作台使用指南.md#清除平台日志数据)作用于平台内日志、派生记录及助手对话。采集、分析、调查、试跑有排队或执行中任务、关联通知发送中或提交时遇到发布冲突返回 409 `PURGE_BUSY`。预览版本失效或提交空范围返回 409 `PURGE_CHANGED`，需重新核对。确认短语错误或附加筛选返回 422。成功后 `cleanup_pending=true` 表示数据库已提交，仍需核验原文清理，不应重复提交。

补录的 `config` 为最多 4 KiB 的 JSON，包含 `format,source_host` 和适用的年份、时区。`file` 上限 4 MiB，整个请求上限 4 MiB 加 16 KiB。单行最多 64 KiB，最多 100000 行，补录允许末行无换行符。服务按解析配置、原文摘要和解析版本复用数据集，无需幂等键。复用时校验存档文件，返回当前显示名称和对象版本，写入复用审计，不创建第二个自动任务。超限可返回 413 `INPUT_LIMIT_EXCEEDED` 或解析阶段的 422 `LINE_TOO_LONG`、`LINE_LIMIT_EXCEEDED`。队列满返回 429 `ANALYSIS_QUEUE_FULL`，本次补录未发布。

数据集含 `id,digest,format,source_host,parser_version,status,total_lines,valid_lines,ignored_lines,error_lines,created_at_us` 以及适用的 `year,timezone`。采集批次另有 `batch{source_id,generation,start_offset,end_offset,first_line}`。至少一条有效事件时为 `ready`，存在匹配的启用规则才自动排队。全部无效时为 `failed`，可查诊断。

[事件](../../engine/event/event.go)含 `schema_version,event_id,event_index,dataset_id,event_time_us,source,source_host,kind,src_ip,raw_ref` 以及适用的 `user,ssh,http`。`raw_ref` 含 `file_id,line_no,raw_hash`。查看跨批次告警原文时，使用证据事件所属的 `event.dataset_id` 和 `event.raw_ref.line_no`，因为运行快照中的序号可能与原批次不同。

## 规则治理与沙箱

| 方法与路径 | 权限 | 请求与成功结果 |
| --- | --- | --- |
| `POST /api/v1/rules/validate` | 分析 | 正文直接传规则对象，返回 `rule_id,spec_hash,engine_semantics_version`，校验失败返回 422 和字段路径 |
| `POST /api/v1/rules` | 管理 | 正文直接传规则对象，201 创建首份草稿，返回草稿详情 |
| `GET /api/v1/rules/drafts` | 管理 | 草稿分页，支持 `q` 按规则 ID 子串匹配，返回 `rule_id,draft_revision,updated_at_us` |
| `DELETE /api/v1/rules/{id}/draft` | 管理 | 提交 `draft_revision`，隐藏该修订，重新创建时修订继续递增。返回 `{deleted:true}` |
| `DELETE /api/v1/rules/{id}/published` | 管理 | 提交 `row_version`，停用并移出列表，返回 `{deleted:true}`。保留草稿、版本和显式复核，重新启用可恢复 |
| `GET /api/v1/rules/{id}/draft` | 管理 | 返回草稿详情，含校验结果、`draft_revision,row_version,spec,updated_at_us` |
| `PUT /api/v1/rules/{id}/draft` | 管理 | `draft_revision,spec`，路径与 `spec.rule_id` 一致。修订 0 创建，否则按原修订更新，返回新草稿 |
| `POST /api/v1/rules/{id}/publish` | 管理 | `draft_revision` 为正整数，`row_version` 取草稿详情中的对象版本（从未发布时为 0）。201 返回发布记录 |
| `GET /api/v1/rules/hosts/list` | 全部 | 主机与日志类型组合分页，支持 `q` 按主机名子串查找。来源为未删除的登记主机和可用数据集，按 `source_host,source` 排序 |
| `GET /api/v1/rules/hosts/selection` | 全部 | 查询参数 `source_host,source` 精确匹配。返回这两个字段、`row_version,catalog` 和 `rules[]`，每条含 `rule_id,name,version,enabled` |
| `PUT /api/v1/rules/hosts/selection` | 管理 | 查询参数同上。正文提交读取时的 `row_version,catalog` 及 `rule_ids` 数组。返回保存后的选择。主机设置或可选版本变化返回 409，未知主机、重复或不匹配的规则返回 422 |
| `PATCH /api/v1/rules/{id}/enabled` | 管理 | 兼容旧客户端，修改未单独配置主机使用的默认值或恢复删除的规则。`enabled,row_version`，返回发布记录。启停改变时递增对象版本，保留检测版本 |
| `GET /api/v1/rules` | 全部 | 最新发布记录数组，支持 `source,type,enabled,severity,q,deleted`。`q` 查询名称或规则 ID，`deleted=true` 仅查已移出规则，默认仅查当前规则。启用值为 `true` 或 `false`，不分页 |
| `GET /api/v1/rules/{id}` | 全部 | 最新发布记录。管理员还可读取 `draft`，未发布时可仅有草稿 |
| `GET /api/v1/rules/{id}/versions` | 全部 | 发布记录按版本倒序分页 |
| `GET /api/v1/rules/{id}/versions/{version}` | 全部 | 版本为正整数，返回该版本的发布记录 |
| `POST /api/v1/rules/sandbox` | 分析，需键 | `dataset_id,spec`，选择来源匹配且有 1–10000 条事件的单个 `ready` 数据集，202 返回沙箱任务 |
| `GET /api/v1/rules/sandbox/{id}` | 分析 | 仅本人或管理员可查，过期或他人的不可见任务返回 404，审计者返回 403 |

[规则对象](../../engine/rule/rule.go)的输入与规范化结果分别最多 64 KiB，带 `spec` 的外层请求最多 65 KiB。各层按字段名精确匹配，拒绝重复键、大小写别名和未知字段。必填 `schema_version=1`、`rule_id`、`name`、`source`、`type`、`severity`、`group_by`（1–4 个不重复字段）及 `window_seconds`（1–86400），`description` 可选。`rule_id` 以字母或数字起始，允许 ASCII 字母、数字、下划线、短横线，最多 64 位。建议避开静态路由段 `drafts` 等名称。

| 类型与可直接校验的样例 | 附加字段 |
| --- | --- |
| [count](../../engine/testdata/rules/R-001.json) | `where` 条件与 `threshold`（1–10000） |
| [distinct](../../engine/testdata/rules/R-002.json) | `where,threshold` 同上，另需字符串或整数类型的 `distinct_field` |
| [sequence](../../engine/testdata/rules/R-003.json) | `stages` 顺序为 `start,finish`，每阶段含 `stage_id,min_count,where`，前者 1–10000 次，后者固定 1 次。省略顶层 `where,threshold,distinct_field` |

发布记录含 `rule_id,name,source,type,enabled,row_version,published_by,published_by_username,published_at_us,draft_revision` 及不可变 `snapshot{spec,version,spec_hash,engine_semantics_version}`。历史记录中的启用状态与对象版本取当前值。重复发布同一修订或旧版本写入返回 409 `VERSION_CONFLICT`。同一来源最多启用 100 条规则。

沙箱任务返回 `id,dataset_id,status,snapshot,findings,stats,created_at_us,expires_at_us` 和可选 `error_code`，状态为 `queued,running,succeeded,failed`。结果自创建起保留 24 小时，独立于正式告警与通知。最多允许 32 个排队或运行中的沙箱任务，每人最多 4 个。超限返回 429 `SANDBOX_QUEUE_FULL`，幂等键冲突返回 409 `SANDBOX_CONFLICT`。

## 正式分析任务

| 方法与路径 | 权限 | 请求与成功结果 |
| --- | --- | --- |
| `POST /api/v1/tasks` | 分析，需键 | `dataset_id` 指向 `ready` 数据集。可传 `rules` 数组，每项含 `rule_id,version`，202 返回任务 |
| `GET /api/v1/tasks` | 全部 | 任务分页，按创建时间倒序，支持组合 `source_host,dataset_id,status,origin,q,from_us,to_us`。`q` 查显示名称或任务 ID。`origin` 取 `automatic,manual,rerun`，时间按创建时间。来源主机名去除首尾空白后按字面子串匹配，ASCII 字母忽略大小写，空值不限，最多 8192 字节，先筛选再分页 |
| `GET /api/v1/metrics/summary` | 全部 | 按创建时间汇总数据集、解析错误行、正式告警及分析任务。可选 `from_us,to_us`，不接受分页参数。口径见[工作台指标](../Implementation/WP-16_工作台指标与来源状态.md) |
| `PATCH /api/v1/tasks/{id}` | 管理 | `tasks.edit`，提交 `display_name,row_version`，返回 `deleted=false` 和递增后的版本。初始版本 1 |
| `DELETE /api/v1/tasks/{id}` | 管理 | `tasks.delete`，提交 `row_version`，仅限已结束任务，保留统计、历史详情与原快照重跑，返回 `deleted=true` 和新版本 |
| `GET /api/v1/tasks/{id}` | 全部 | 返回任务、冻结的输入和运行统计 |
| `POST /api/v1/tasks/{id}/rerun` | 分析，需键 | 正文为 `{}`，仅对 `succeeded` 或 `failed` 的任务按原快照重跑，202 返回新任务 |
| `GET /api/v1/tasks/{id}/alerts` | 全部 | 关联告警分页，可选 `view=summary`，`total` 返回当前筛选的总条数，支持 `status,dataset_id,severity,rule_id,src_ip,from_us,to_us`。新建和复用数取自任务，告警项无 `is_new` 字段 |

[工作台](../../frontend/src/features/overview/Overview.tsx)按浏览器本地时区计算日期范围，周一为一周起点。起始日零点和结束日次日零点前一微秒分别转换为 `from_us` 和 `to_us`。URL 与 API 保留 UTC 微秒，[重新提交未改动的筛选值](../../frontend/src/shared/api/business.ts)会保留原微秒边界。摘要按创建时间统计，告警列表按触发时间筛选，两处同时段的数量可能不同。

任务对象的 `source_host` 为输入数据集的来源主机，`first_event_us` 和 `last_event_us` 为本批次有效事件的最早和最晚 UTC 微秒时间，不包含历史回放前缀。两者可相同。任务创建时间仍为 `created_at_us`。

创建及重跑任务仅使用 JSON 正文和幂等请求头，额外查询参数返回 422。任务告警路径必须包含任务 ID，空路径段不能用来查询所有告警。

`POST /tasks` 请求体上限为 16 KiB，能容纳 100 条最长 ID 的紧凑规则引用。只有省略 `rules` 才选用主机设置，显式 `null` 或空数组均返回 422。此限制仅适用于创建复核任务，主机规则选择的空数组仍表示暂停自动分析。

自动分析和省略 `rules` 的复核都按来源主机名和日志类型读取设置。未配置时对象版本为 0，沿用默认启用规则。单独保存后只按选中的规则编号取最新兼容发布版本，上限 100 条，空数组表示全部停用。删除规则对全部主机生效，恢复后仍按各自保存的编号匹配。重跑保持原任务快照。

显式选择时传 1–100 条来源兼容的发布记录，规则 ID 不重复，版本为正整数，允许已停用规则的历史版本。默认选择无匹配时手动创建返回 422 `NO_MATCHING_RULES`。运行中重跑或幂等键冲突返回 409 `ANALYSIS_CONFLICT`，语义版本不匹配返回 409 `ENGINE_VERSION_UNAVAILABLE`，活动任务达 256 个时返回 429 `ANALYSIS_QUEUE_FULL`。

告警详情和列表均含顶层 `source_host,rule_name`，分别取自告警对应的数据集和触发时的规则版本。两个告警列表 `GET /api/v1/alerts` 和 `GET /api/v1/tasks/{id}/alerts` 默认返回完整告警。指定 `view=summary` 时，`finding` 仅含 `rule_id,rule_version,severity,trigger_time_us,group_values`。筛选、排序、分页、总数与其他字段不变。其他 `view` 值返回 422。按 ID 取详情仍返回完整命中。证据分页与处置历史各自在一次只读事务中校验告警并读取当前页。证据序号、时间、阶段、事件或原文引用与快照不一致时返回 500，告警已清除时返回 404。分步部署时先完成[目标版本的全部迁移](数据库设计_v1.md#6-迁移恢复与复核)，再更新 API 和 Web。

[任务](../../backend/internal/analysis/service.go)包括 `id,dataset_id,created_by,origin,created_at_us,snapshot,snapshot_hash,total_events,processed_events,status,phase,new_alerts,reused_alerts,stats` 及适用的 `started_at_us,finished_at_us,error_code`。`origin` 取 `automatic,manual,rerun`，`status` 取 `queued,running,committing,succeeded,failed`。轮询至成功或失败后停止。失败时检查 `phase` 和 `error_code`，暂存结果不可作为正式告警读取。

任务读取、领取和重跑检查快照原始字节的 SHA-256、结构与数据集归属。校验失败时，任务列表和详情保留元数据、状态、统计与 `snapshot_hash`，省略 `snapshot` 并返回 `error_code=INPUT_SNAPSHOT_INVALID`。新领取的损坏任务以失败结束，按损坏快照重跑返回 409。沙箱快照无法解析或归属不符时也省略快照并报告同一错误码。

[快照](../../backend/internal/analysis/selection.go)包括 `dataset_id,dataset_digest,parser_version,engine_build,ordering_version,run_options`，单规则使用 `rule`，多规则使用 `rules[]`，每项对应不可变的规则快照。采集前缀还包含 `source_scope{source_id,generation,end_offset}`，受控交接后的任务另含 `source_scope.ordinal`，使用 `event-time-generation-offset-v3` 顺序读取封存前代和目标前缀。仅由触发事件所在批次发布新结果。无此前缀的历史任务按原单批次范围重跑。

## 告警、证据与处置

| 方法与路径 | 权限 | 请求与成功结果 |
| --- | --- | --- |
| `GET /api/v1/alerts` | 全部 | 告警分页，可选 `view=summary`，支持 `source_host,status,dataset_id,severity,rule_id,src_ip,task_id,assignee_id,from_us,to_us`。主机名匹配方式与任务列表一致。`total` 为分页前符合条件的告警总数，超出末页仍返回总数。与当前页共用只读快照。按触发时间倒序、同一微秒按告警 ID 升序。IP 匹配任一证据，每条告警只计一次 |
| `GET /api/v1/alerts/{id}` | 全部 | 返回 `id,source_host,rule_name,finding,status,assignee_id,assignee_username,row_version,created_at_us`，未分配时负责人字段为空字符串 |
| `GET /api/v1/alerts/{id}/evidence` | 全部 | 证据分页，每项含 `ordinal,stage_id,event`，按从 1 开始的序号升序 |
| `GET /api/v1/alerts/assignees` | 管理 | 可转派账号分页，返回已启用的管理员与分析员的 `id,username,role` |
| `GET /api/v1/alerts/{id}/actions` | 全部 | 处置记录按版本倒序分页 |
| `POST /api/v1/alerts/{id}/claim` | 分析，需键 | `row_version`，认领未分配的 `open` 告警，转为 `acknowledged`，返回处置记录 |
| `POST /api/v1/alerts/{id}/assign` | 管理，需键 | `row_version,assignee_id,reason`，仅转派已认领告警，新负责人必须有效且与原负责人不同，返回处置记录 |
| `POST /api/v1/alerts/{id}/actions` | 分析，需键 | `row_version,action,reason`，限管理员或当前负责人。`comment` 追加备注，`close` 或 `false_positive` 仅用于已认领的告警，返回处置记录 |

`severity` 取 `low,medium,high,critical`。`status` 取 `open,acknowledged,closed,false_positive`，另可用 `active` 合查前两者。时间筛选依据触发时间。`dataset_id` 按拥有触发事件的批次筛选。[Finding](../../engine/finding/finding.go) 含规则身份、版本、`spec_hash`、`engine_semantics_version`、`severity`、`detection_type`、`group_fields`、`group_values`、窗口、触发事件、计数、`reason_code`、`evidence[]`、`fingerprint` 和 `result_digest`。跨批次的 `finding.dataset_id` 表示来源范围，原文定位应读取证据接口的 `event`。

除认领外，`reason` 去除首尾空白后需要 1–2000 个字符，不能包含空字符。每次成功操作（包括备注）使 `row_version` 加一，终态仅能追加备注。处置记录包括 `id,alert_id,actor_id,actor_username,action,reason,created_at_us`，以及 `from_status,to_status,from_assignee_id,to_assignee_id,from_assignee_username,to_assignee_username,from_row_version,row_version`。版本过旧、非法状态转换、幂等键冲突分别返回 409 `ALERT_VERSION_CONFLICT`、`ALERT_STATE_CONFLICT`、`IDEMPOTENCY_CONFLICT`。

对新的非认领操作，服务先检查当前对象权限，再比较版本。告警已被转派时，原负责人以 analyst 身份提交旧表单会收到 403 `PERMISSION_DENIED`。同一操作者有操作权限且使用原幂等键、原输入重试已成功的动作时，返回保存的动作记录。客户端仍需重新读取告警以获取最新状态。

## 工作台助手与 MCP

以下接口要求有效的工作台会话和 `metrics.read`，拒绝额外查询参数。POST、DELETE 还需同源 `Origin` 和会话的 `X-CSRF-Token`。工具逐项按权限过滤并重新校验对象。见[实现决策](../ADR/019_工作台助手与MCP.md)。

| 接口 | 参数与结果 |
| --- | --- |
| `GET /api/v1/agent` | 返回 `model_available,unavailable,skills,tools`。配置 DeepSeek 官方服务时另返回 `provider="DeepSeek"`。配置状态不保证实时可达，不返回地址或密钥 |
| `POST /api/v1/agent/chat` | 48 KiB 以内。`message` 和 `skill` 二选一，消息最多 1000 字符。可带 `context={kind,id}`。返回 `answer,steps,items` 和互斥的可选 `proposal` 或 `batch`。传入 `conversation={id,row_version}` 时保存并附加更新后的 `conversation` 摘要 |
| `GET /api/v1/agent/conversations` | 当前账号、当前角色的 `limit,offset` 分页，按更新时间倒序、ID 升序。摘要含 `id,title,row_version,updated_at_us` |
| `GET /api/v1/agent/conversations/{id}` | 返回摘要和最多 30 轮 `entries`，按对话顺序排列，每轮含 `question,answer,steps,items,created_at_us`。无权读取和记录不存在均为 404 |
| `DELETE /api/v1/agent/conversations/{id}` | 提交 `{"row_version":正整数}`，匹配所有者、角色与版本时删除，成功返回 `{"deleted":true}`。条件不匹配返回 409 |
| `POST /api/v1/agent/mcp` | 上限 64 KiB。单条 JSON-RPC 2.0 消息，直接返回协议结果或错误，保留 `X-Request-ID`。通知返回空体 202，GET 返回 405 |

新对话用客户端生成的小写 UUID v4 和版本 0，首轮成功后版本为 1。续聊提交当前版本，服务器只读取同一对话最近四轮并拒绝附加 `history`。版本冲突、记录已删除或生成期间发生全量清除返回 409 `CONVERSATION_CHANGED`。问答写入和删除分别审计 `conversation.append`、`conversation.delete`。兼容不带 `conversation` 的临时调用，允许最多四条 `history=[{question,answer,targets}]`，不写入历史。

对话使用临时编号，页面和 MCP 使用业务对象编号。`kind` 取 `alert,task,source`。`proposal` 含 `kind,id,action`，告警与日志源带 `row_version`，需要理由时附 `reason`。准备操作不执行对应业务动作。确认时分别调用原 `claim`、`actions`、`investigations`、`rerun` 或日志源 `test,retry` 接口，采用各自的参数、授权、版本、幂等和审计规则。对话入参错误返回 422，模型并发已满返回 429，模型调用失败返回 502，未配置模型、查询或存储不可用返回 503。

每条消息最多 5 次模型请求、8 次不同业务查询和 20 个展示对象。相同查询在本条消息内复用结果，`steps` 只列实际成功的步骤。达到本地上限时保留已查结果，收尾轮不再执行工具。若模型服务在已有成功查询后返回 429，助手以 200 返回带限流说明的部分结果，不自动重试。没有可用结果时仍返回 502。

### 批量处置预览

`skill=alert-batch` 或消息「批量认领」预览最新 5 条 `open` 告警。「认领这些告警」只使用上一轮告警列表的编号，拒绝混有其他对象的列表。预览要求 `alerts.read,alerts.claim,alerts.act`。客户端只提交已确认的条目，不能用对话存档恢复操作。

MCP 工具 `prepare_alert_batch` 与助手共用校验。仅接受 1–20 个互异的告警 `ids` 与同一个 `action`。`claim` 禁止带理由，`comment,close,false_positive` 需要 1–2000 字符的共同 `reason`。模型生成的共同理由必须出自本轮用户消息。未知编号使整份预览失败，已知但无权处置或状态不符的告警在 `items` 标明跳过。以下编号为示例，实际调用只能使用查询返回的业务编号。

```json
{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"prepare_alert_batch","arguments":{"ids":["alert_a","alert_b"],"action":"claim"}}}
```

工具结果与对话回复中的 `batch={action,reason?,targets:[{id,row_version}]}` 只包含当前可操作项。无可操作项时省略 `batch`。版本只能由服务端读取。确认后按选中的编号和原版本逐条调用 `claim` 或 `actions`，每条独立鉴权、校验和审计，重试沿用该条原幂等键。未提供直接写入的 MCP 工具。

### MCP 调用顺序

使用[无状态 Streamable HTTP](https://modelcontextprotocol.io/specification/2025-11-25/basic/transports)。经工作台认证的客户端发送 `Content-Type: application/json` 和 `Accept: application/json, text/event-stream`。先发送以下初始化消息，协商后发送 `notifications/initialized`，后续请求使用 `MCP-Protocol-Version: 2025-11-25`。客户端需持有受控业务会话并满足上述同源与 CSRF 约束，模型密钥不能用于访问 MCP。

```json
{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-11-25","capabilities":{},"clientInfo":{"name":"workspace","version":"1"}}}
```

`ping` 检查连通性。`tools/list` 返回当前工具及输入约束。`tools/call` 可按以下格式查询。结果含 `content` 和 `structuredContent`。`workspace_summary` 汇总全时段，`list_alerts,list_tasks,list_sources` 接受各自的筛选和 0–1000 的 `offset`，每页 5 条，`has_more` 标明还有记录。`get_alert,get_task` 读取单项。`prepare_alert` 接收 `id,action` 及按需填写的 `reason`，`action` 取 `claim,comment,close,false_positive,explain,related`。`prepare_rerun` 接收任务 `id`。

```json
{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"list_alerts","arguments":{"severity":"high","offset":0}}}
```

`list_alerts` 支持 `owner=me`、`rule_id`、`severity`、`status` 和 `limit`（1–20，默认 5），默认状态为 `active`。摘要包含符合条件的总数，条目含归属类别和触发时间。`alert_history` 查告警状态变化，`task_alerts` 查任务新增及复用的告警，均接受 `id,offset`，每页 5 条。`get_source` 接受日志源 `id`，返回健康度及最近 5 次执行摘要。`prepare_source_test` 和 `prepare_source_retry` 仅向具有 `sources.read` 和对应 `sources.test` 或 `sources.retry` 的管理员开放，只接受现有日志源 `id`，不接受连接参数。

`prompts/list`、`prompts/get` 按名称提供技能提示。`resources/list`、`resources/read` 按 `netsentinel://skills/<名称>/SKILL.md` 提供原文。`resources/templates/list` 返回空表。无动态订阅或服务端主动推送。未知方法、参数无效和资源不存在分别使用 `-32601`、`-32602` 和 `-32002`。业务调用失败以 `isError=true` 表达。

## 告警调查

[路由](../../backend/internal/api/investigations.go)沿用业务会话。读需要 `alerts.read`，写需要 `alerts.act`、Origin、CSRF 和单个 `Idempotency-Key`。创建和取消分别按操作者和键去重，写入 `investigation.start`、`investigation.cancel` 审计。除历史分页外不接收查询参数。

| 接口 | 权限 | 请求与结果 |
| --- | --- | --- |
| `POST /api/v1/alerts/{id}/investigations` | 分析，需键 | 仅 `{"goal":"related"}` 或 `{"goal":"explain"}`。202 返回运行摘要 |
| `GET /api/v1/alerts/{id}/investigations` | 全部 | `limit,offset` 分页，新建时间倒序，同时间按 ID 升序。附 `unavailable`，空串表示配置可用 |
| `GET /api/v1/investigations/{id}` | 全部 | 运行摘要和当前保存的 `steps,facts,report`。未开始或未生成时相应字段可空或缺省 |
| `POST /api/v1/investigations/{id}/cancel` | 发起人或管理员，需键 | 仅 `{}`。200 返回已取消的运行摘要。相同键重试可取原结果 |

摘要含 `id,alert_id,actor_id,goal,status,reason,created_at_us` 和可选 `finished_at_us`。状态为 `queued,running,succeeded,inconclusive,failed,cancelled`。步骤含 `tool,purpose,count,summary,elapsed_ms`。`facts` 按本次引用索引，事件使用 `dataset_id,line_no` 定位原文，`origins` 标识出处，查询 `scope` 标明起止微秒、首末事件、偏移、结果引用及是否截断。报告含 `decision,summary,refs,timeline,hypothesis,alternative,missing,check,draft`。只有显式调用原处置接口才提交备注。

新报告的 `summary` 说明事件经过，新增可选字段 `impact` 说明可能原因和影响，`missing` 记录范围限制，`check` 给出处置或补查建议。`draft` 汇总上述内容。旧记录保留原字段。未完成的报告省略 `impact`。

`succeeded` 只核验事件事实或限定范围的查询结果。SSH 失败后查询成功登录的首页为空且没有已读反例时，`decision=no_success_in_scope`。若来源末条记录早于查询窗口末端，返回 `inconclusive` 并提示补充日志。否则返回 `succeeded`，仅说明已查范围内未见后续成功。两者均不能推断日志连续或没有风险。

权限或会话错误沿用通用约定。未知对象 404，状态或同键异参冲突 409，参数错误 422，活动上限 429，未启用或服务不可用 503。受理后模型服务故障、撤权、超时、数据一致性错误和持续重复查询进入 `failed`，原因见 `reason`。证据不足可返回 `inconclusive` 和有限报告。

请求次数或上下文长度达到上限且模型未提交有效报告时，若已有可核对的事实，服务返回 `status=inconclusive`、`report.partial=true` 和 `report.decision=inconclusive`。引用和时间线由服务端从本次已读事实生成，`reason` 说明遇到的上限。没有可核对记录时仍为 `failed`。其他报告及旧记录省略 `partial`。

## 飞书配置与投递

| 方法与路径 | 权限 | 请求与成功结果 |
| --- | --- | --- |
| `GET /api/v1/notifications/config` | 管理 | 返回 `revision,enabled,configured,secret_configured,key_available,severities,detection_types` 及可选 `webhook_masked` |
| `PUT /api/v1/notifications/config` | 管理 | `revision,enabled` 及可选 `webhook,secret,clear_secret,severities,detection_types`，初次修订为 0，返回递增修订后的脱敏配置 |
| `POST /api/v1/notifications/test` | 管理，需键 | 当前正整数 `revision`，202 返回不关联业务告警的测试投递 |
| `GET /api/v1/notifications/deliveries` | 全部 | 投递分页，支持 `status,alert_id`，按创建时间倒序 |
| `GET /api/v1/notifications/deliveries/{id}/attempts` | 全部 | 尝试分页，按序号倒序，返回 `attempt_no,started_at_us,finished_at_us` 和可选 `error_code` |
| `POST /api/v1/notifications/deliveries/{id}/retry` | 管理，需键 | `row_version,reason`，仅可重投 `dead`。理由为 `remote_recovered`、`configuration_verified` 或 `operator_recheck`。202 返回同一投递，重置本轮次数，保留历史和原配置修订 |

自动投递仅匹配新告警。级别 `severities` 支持 `critical,high,medium,low`，检测类型 `detection_types` 支持 `count,distinct,sequence`。两项均为非空、无重复的字符串数组，组内任选，组间同时满足。空数组、重复值或未知值返回 422 `NOTIFICATION_INPUT_INVALID`。省略时保留原选择，首次默认严重、高危及全部检测类型。修改不影响已入队消息。

启用需有符合[服务端校验](../../backend/internal/notify/feishu.go)的飞书机器人地址。省略或留空 `webhook,secret` 会沿用原值。`secret` 最多 256 字节，清除时传 `clear_secret=true` 且不传新密钥。通知停用时提交新测试或重投返回 409 `NOTIFICATION_DISABLED`，版本、状态或幂等冲突返回 409 `VERSION_CONFLICT`，缺少部署密钥或无法解密返回 503 `NOTIFICATION_UNAVAILABLE`。

投递含 `id,channel,status,config_revision,attempts,cycle_attempts,next_at_us,created_at_us,updated_at_us,row_version` 及可选 `alert_id,error_code`。`status` 取 `pending,sending,sent,retry_wait,dead`。应以同一投递的状态及尝试记录判断发送结果。

`key_available` 表示已配置服务端密钥且能读取当前修订。仅历史修订不可读时，对应投递进入 `dead`，错误码为 `CONFIG_UNAVAILABLE`，不新增网络尝试。重投前必须恢复原修订。投递存在性与尝试分页在同一只读事务内确认。

## 合成示例与验证

新库执行[注册设置迁移](../../backend/migrations/0009_registration_settings.sql)后，首次以管理员读取审核设置，预期返回 200。下例使用合成的请求标识。

```json
{
  "data": {"require_approval": true, "row_version": 1},
  "request_id": "00000000000000000000000000000001"
}
```

在隔离环境中，以管理员身份补录[合成 SSH 文件](../../backend/testdata/logs/ssh_r001_hit.log)，`config` 传 `{"format":"ssh_rfc3339","source_host":"server-node-01"}`。以下示例演示分析员显式复核内置 R-001 v1。用补录响应的 `data.dataset.id` 替换请求中的 `dataset-example`，由浏览器携带会话 Cookie 和同源请求头。示例仅用占位符表示认证信息。

```http
POST /api/v1/tasks HTTP/1.1
Host: netsentinel.example
Origin: https://netsentinel.example
Content-Type: application/json
Cookie: netsentinel_session=<会话占位符>
X-CSRF-Token: <令牌占位符>
Idempotency-Key: review-example-001

{"dataset_id":"dataset-example","rules":[{"rule_id":"R-001","version":1}]}
```

收到 202 后，按 `data.id` 查询任务至终态，预期为 `succeeded`。同一键和输入重试仍应得到相同 ID。读取任务关联的告警应有一条，证据共五条。自动任务可能已先发布该告警，手动复核可计入 `reused_alerts`。若用原键改传另一数据集，预期得到 409。下例中的请求标识为合成值。

```json
{
  "error": {
    "code": "ANALYSIS_CONFLICT",
    "message": "幂等键已用于其他请求，或原任务尚未结束"
  },
  "request_id": "00000000000000000000000000000002"
}
```

在 `backend/` 运行 `go test -count=1 ./internal/api ./internal/collection`，可复核[权限、复核与重跑](../../backend/internal/api/analysis_test.go)、[注册审核](../../backend/internal/api/registration_settings_test.go)、[补录与原文查询](../../backend/internal/api/datasets_test.go)、[采集恢复](../../backend/internal/collection/worker_test.go)和[通知重投](../../backend/internal/api/notifications_test.go)。测试使用临时数据或合成服务，不证明真实外部目标可用。
