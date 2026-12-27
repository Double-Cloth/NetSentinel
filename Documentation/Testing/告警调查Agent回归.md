# 告警调查 Agent 隔离回归

关联 [#266](https://github.com/Double-Cloth/NetSentinel/issues/266)、WP-14/16/17。[协议测试](../../backend/internal/agent/agent_test.go)使用临时 SQLite、真实导入与分析、原生 HTTP 适配器以及仅测试可用的回环模型。无需配置真实密钥。禁止连接工作实例。

## 重现命令

在仓库根目录运行以下 PowerShell 命令。测试读取[合成样例](ManualBrowserTests/01-shift-ssh.log)，仅在内存裁剪副本。

```powershell
Push-Location backend
try {
  go test -count=1 -v ./internal/agent
  go test -race ./internal/api ./internal/repository ./internal/analysis
} finally { Pop-Location }
```

浏览器按[隔离步骤](WP-17_隔离浏览器回归.md)安装锁定依赖、构建前端和服务端并执行 `python deploy/browser_regression.py <后端产物>`。脚本在临时目录独立迁移、建号并启动 API、Web 和[回环模型](../../deploy/browser_agent_test.py)。生产服务不加载测试代码。

## 工作台助手

在 `backend/` 执行 `go test -run 'TestWorkspace|TestConversation|TestSavedChat|TestUpgradeAgentConversations' ./internal/agent ./internal/api ./internal/repository`。覆盖原库升级、历史归属、同账号变更角色、只读预览、模型上下文隔离、越权调用、事务回滚及清除期间返回的旧结果。

浏览器仍使用上面的隔离命令。回环模型先查询高危告警，下一轮根据临时引用请求认领。页面通过真实接口查询 R-003，检查取消没有认领，再确认并核对负责人。展开并切换两段对话，核对草稿独立，刷新后旧预览不再有确认按钮。另一标签页先追加问答时，当前页应收到冲突，重新打开后保留输入和另一页的内容。375px 深色模式下检查删除确认、断网重试及账号失效。另核对审计者工具清单与待授权主机拒绝连接测试。该回归复用登录会话，避免触发测试账号每分钟 10 次的登录上限。

在能力响应中带上服务商名称，确认助手标题不显示该标识。分别在悬浮窗、展开视图和手机上点历史对话的垃圾桶，确认弹窗覆盖工作台顶栏，默认聚焦「取消」。按 Escape 后历史列表位置与草稿应保持不变。模拟删除请求断网，检查错误在弹窗内显示，恢复后确认删除并核对列表和焦点。

2026-12-27 在 Windows 临时库用本机 Python MCP SDK 2.2.0 连接工作台端点。使用合成管理员会话、Origin 和 CSRF 完成握手，协商版本为 `2025-11-25`。实测 ping、8 个工具、4 个提示和 4 个资源的发现、告警研判技能的读取以及空库统计查询。该客户端仅用于互操作核验，项目未新增运行依赖。

### 查询上限和批量认领

[#278](https://github.com/Double-Cloth/NetSentinel/issues/278) 使用[回环模型](../../backend/internal/agent/deepseek_test.go)核对两轮共 6 次查询可正常作答、同轮 10 次查询中只执行 8 次、默认参数等价时复用结果、收尾拒绝继续调用，以及上游 429 时不重试、不回显供应商正文。首次即 429 仍返回明确错误。未使用外部模型复核此变更。

[批量测试](../../backend/internal/agent/alert_batch_test.go)核对目标数量、重复或跨类型引用、角色权限、共同理由、版本冲突、幂等审计和历史隔离。用临时库和 Python MCP SDK 2.2.0 复测，管理员发现 14 个工具、5 个提示、5 个资源。新提示与资源原文一致。按查询结果逆序预览两条合成告警，编号顺序和版本正确，前后告警查询结果一致。

另在隔离库将 SSH 夹具的目标来源 IP 替换成 11 个不同的文档示例地址，产生 22 条告警。通过 MCP 查询并预览前 20 条，核对 `has_more` 为真。测试客户端通过原业务接口逐条确认 20 次认领、20 次备注、10 次关闭和 10 次标记误报。每个动作以原键重放一次，均返回原处置记录。选中项各有 3 条历史，其余 2 条保持待认领。

浏览器复用管理员会话，另补录一份替换合成主机名的 SSH 夹具。用空格选择后取消，从「告警研判」进入「认领这些告警」，核对两条已认领告警均跳过。在「批量认领」中全选两条待认领告警，分别检查 1440px 和 375px 深色界面。第二条写入后中断回执，重试只发出该条原请求，两条处置历史各一条，刷新对话后均无确认按钮。

## DeepSeek 联测

2026-12-27 在 Windows 临时库用合成样例 A 接入 DeepSeek 官方 `deepseek-flash`。原实现两次收到包含三个工具调用的 HTTP 200 响应，均被单调用校验拒绝。[修复 #272](https://github.com/Double-Cloth/NetSentinel/issues/272) 后，值班概览和高危告警查询均可继续回答。浏览器打开 R-003、追问认领并取消，未提交认领。R-001 的命中解释和关联调查分别通过报告核验。测试未读取工作库，未保存密钥或原始模型响应。

[离线测试](../../backend/internal/agent/deepseek_test.go)覆盖多调用配对、对象去重、调用间撤权、拒绝混合操作、兼容服务和错误脱敏。执行 `go test -run 'TestWorkspace|TestDeepSeek|TestInvestigationProtocol' ./internal/agent` 即可复核，不访问外部服务。

## 同目标、不同观察

均从 R-001 核查关联行为。前三组共享开头 `get_alert → get_rule_version → list_evidence → find_related_alerts`。每组最后均执行两次 `finish_investigation`，第一次故意传入无效引用，被拒绝后根据错误观察重新提交。断言消息历史包含逐轮真实观察和匹配的调用 ID，检查原告警完整内容与零处置历史。

| 实验 | 观察与分支 | 实测结果 |
| --- | --- | --- |
| A 原件与默认规则 | 查到 R-003，再调 `list_evidence` | ops 的 2、4、5、7、9 行在两个告警间去重，10 行成功晚 11 秒。5 次失败、1 次成功，succeeded |
| B 去掉第 10 行 | 关联为空，调用 `search_context_events(later_success)`，首页 0 条 | 最后事件是第 9 行，未覆盖后续时段。仅在已查范围内未见同组成功，inconclusive |
| C 只安装 R-001 | 关联为空，调用相同事件工具，返回第 10 行 | 第 10 行为调查补充事件，未虚构关联告警，succeeded |
| D 原件换路径 | 读完命中证据直接调 `search_context_events` | 未调用关联告警工具，同样核实第 10 行，succeeded |

第 6 行账户不同，第 8 行账户和来源不同，均不计入。第 10 行从未写回 R-001。回归另外覆盖越权引用、参数注入、普通文本、重定向、超限、重复、超时、撤权、并发幂等、取消、重启和清除回滚。浏览器检查从告警查看时间线、刷新后回看、保留已有备注、空表单填入、断网恢复、角色与过期会话。

表中四组对照使用回环模型。真实模型联测只覆盖样例 A。其他部署获得授权后可在隔离环境按[配置手册](../../deploy/README.md#告警调查-agent)注入模型并重复实验，记录模型版本、实际分支和拒绝原因。不得要求真实模型照抄测试路径，也不要保存包含凭据的请求。
