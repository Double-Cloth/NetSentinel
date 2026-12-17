# 持续运行的 SSH 模拟主机

在仓库根目录执行命令。适合本机演练，使用独立 Compose 项目、内部网络和持久卷，不发布 SSH 端口。登录校验和日志由本地脚本模拟，不会向真实主机尝试登录。工作台通过实际的只读 SFTP 连接采集，校验固定主机公钥。模拟主机无法访问业务数据卷。

## 启动与接入

先启动主机，再启动工作台。确保 Docker 内部网段 `172.30.139.0/24` 未被占用。已有部署先按[离线备份说明](../../Documentation/Implementation/WP-18_离线数据卷备份恢复.md)备份。此覆盖文件只提供实验来源，已有外部授权清单的部署请另用独立测试环境，不要同时加载两个来源覆盖文件。

```sh
docker compose -f deploy/lab/compose.yml up -d --build --wait
docker compose -f compose.yml -f deploy/compose.lab.yml up -d --build --wait
```

后续启动工作台也要带上两个 `-f` 参数。新环境按[首次启动](../../README.md#首次启动)初始化管理员，已有账号直接登录。

1. 进入「系统设置」→「日志源与采集设置」→「添加主机」，主机名填 `lab-ssh`，格式选 `SSH RFC3339`，采集间隔设为 30 秒，绑定「独立登录测试主机」。已登记同名主机时直接在详情中绑定。
2. 测试连接，启用采集。确认四条规则均已启用。建议在隔离环境关闭外部通知，避免演练告警发往真实值班群。
3. 首次采集会读入已积累的日志。等来源显示成功后执行下方命令，下一次采集后查看「工作台」和「分析任务」。按主机名和终端输出的账号、IP 核对本轮证据，历史批次保留。

## 立即模拟一轮

```sh
docker compose -f deploy/lab/compose.yml exec -T host sh /login.sh test
```

每轮追加 16 行。第一组是同一账号连续五次输错后成功，第二组是来自同一 IPv6 地址的十个不同无效用户名。默认每轮产生以下四条告警。

| 规则 | 场景 | 证据行数 |
| --- | --- | --- |
| R-001 | 同账号多次认证失败 | 5 |
| R-003 | 多次失败后认证成功 | 6 |
| R-004 | 同一地址尝试多个账号 | 5 |
| R-005 | 无效用户密集尝试 | 10 |

## 持续运行与暂停

`stream` 启动时及每 15 分钟自动执行上述场景，期间每隔 8 至 20 秒模拟日常登录，偶尔先输错一次。两个写入入口通过文件锁串行追加。查看实时日志用下方命令，按 Ctrl+C 退出查看，主机继续运行。

```sh
docker compose -f deploy/lab/compose.yml exec -T host tail -f /srv/fixture/export/ssh.log
```

暂停自动写入时执行 `docker compose -f deploy/lab/compose.yml stop stream`，只读采集与手动命令仍可用。恢复用 `docker compose -f deploy/lab/compose.yml start stream`。要停掉整个主机，先在工作台停用来源，再执行 `docker compose -f deploy/lab/compose.yml stop`。使用 `start host stream` 恢复，密钥和日志保留。

日志持续追加。工作台按来源前缀回放，单次分析上限为 10 万事件、2000 个命中和 2 万条证据引用。按默认频率连续数天可能达到命中上限。演练结束后建议暂停写入，长时间演练请规划独立测试环境和存储空间，不要截断已绑定的日志或删除工作卷。
