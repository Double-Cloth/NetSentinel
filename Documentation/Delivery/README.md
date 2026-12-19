# 课程交付证据索引

关联 #28。核对日期：2026-12-19；源码基线：`aebf7f054fca5dab23be645c63b464ef93736f77`。

本索引按项目计划书第 7.2 节组织 D01—D10。已有证据表示文件可以查阅，不表示内容已经正式验收；部分就绪和待真人补充均保留具体缺口。自动校验不访问 GitHub、不验证外部链接或批准，也不重跑产品测试。

## 交付物与缺口

| 编号 | 交付物 / 计划主责 | 状态 | 本地证据 | 尚待完成 |
| --- | --- | --- | --- | --- |
| D01 | README 与项目章程 / A | 已有证据 | [README.md](../../README.md)、[项目章程.md](../Planning/项目章程.md) | 最终课堂版本与选题批准由成员核对 |
| D02 | 调研、SRS 与变更 / A | 已有证据 | [需求调研报告.md](../Planning/需求调研报告.md)、[SRS_v1.0.md](../Requirements/SRS_v1.0.md)、[变更管理.md](../Requirements/变更管理.md)、[追溯矩阵_v1.md](../Requirements/追溯矩阵_v1.md)、[评审与发布记录.md](../Requirements/评审与发布记录.md) | 按最终范围核对需求基线与后续变更 |
| D03 | 分析模型与规约 / B | 已有证据 | [README.md](../../models/README.md)、[crc.md](../../models/crc.md)、[check_models.py](../../models/check_models.py)、[需求分析规约_v1.md](../Requirements/需求分析规约_v1.md) | 结构检查不替代模型语义及课堂评审 |
| D04 | 设计与 API 契约 / B/C | 已有证据 | [概要设计规约_v1.md](../Design/概要设计规约_v1.md)、[数据库设计_v1.md](../Design/数据库设计_v1.md)、[API契约_v1.md](../Design/API契约_v1.md)、[第14周设计评审.md](../Design/第14周设计评审.md)、[NetSentinel-第06课概要设计汇报稿.pdf](../Design/NetSentinel-第06课概要设计汇报稿.pdf)、[详细设计规约_v1.md](../Design/详细设计规约_v1.md)、[第15周设计评审.md](../Design/第15周设计评审.md)、[NetSentinel-第07课详细设计汇报稿.pdf](../Design/NetSentinel-第07课详细设计汇报稿.pdf)、[deployment-v1.puml](../../models/deployment-v1.puml)、[deployment-v1.svg](../../models/deployment-v1.svg)、[architecture-v1.svg](../../models/architecture-v1.svg)、[001_模块化单体与独立引擎.md](../ADR/001_模块化单体与独立引擎.md)、[03_独立规则引擎详细设计.md](../Planning/03_独立规则引擎详细设计.md)、[04_前后端与数据实现设计.md](../Planning/04_前后端与数据实现设计.md)、[010_跨批次来源前缀回放.md](../ADR/010_跨批次来源前缀回放.md)、[012_告警处置事务与幂等.md](../ADR/012_告警处置事务与幂等.md)、[013_受控日志轮转与跨代次回放.md](../ADR/013_受控日志轮转与跨代次回放.md) | 第 14 周概要设计与第 15 周详细设计的人工评审和课堂签字按实际记录补齐 |
| D05 | 源码、CI 与评审 / C | 部分就绪 | [CONTRIBUTING.md](../../CONTRIBUTING.md)、[ci.yml](../../.github/workflows/ci.yml)、[go.mod](../../engine/go.mod)、[go.mod](../../backend/go.mod)、[package.json](../../frontend/package.json)、[v0.3.0.json](../../deploy/release-manifests/v0.3.0.json) | 对照验收 PR 的最终 Review、CI 和正式发布标签 |
| D06 | 测试与性能报告 / D | 部分就绪 | [第15周测试计划.md](../Testing/第15周测试计划.md)、[WP-17_v0.2重跑与故障验收.md](../Testing/WP-17_v0.2重跑与故障验收.md)、[WP-16_告警与任务前端验收.md](../Testing/WP-16_告警与任务前端验收.md)、[WP-17_十万事件引擎性能基线.md](../Testing/WP-17_十万事件引擎性能基线.md)、[WP-17_v0.3集成验收.md](../Testing/WP-17_v0.3集成验收.md)、[wp17-v0.3.0.json](../Testing/wp17-v0.3.0.json)、[benchmark_pipeline.py](../../deploy/benchmark_pipeline.py)、[scheduled_alert_test.go](../../backend/internal/collection/scheduled_alert_test.go) | 复验约定 Linux 目标环境与授权测试群实际收件；跟踪 Windows 直连时的一次连接重置 |
| D07 | 增量计划、评审与回顾 / A | 部分就绪 | [01_详细项目计划书.md](../Planning/01_详细项目计划书.md)、[第15周迭代计划.md](../Iterations/第15周迭代计划.md)、[v0.1.0_交付索引.md](../Implementation/v0.1.0_交付索引.md)、[v0.2_发布准备与回顾.md](../Iterations/v0.2_发布准备与回顾.md)、[v0.2_引擎与幂等抽样复核.md](../Iterations/v0.2_引擎与幂等抽样复核.md)、[v0.3_权限处置通知抽样与回顾.md](../Iterations/v0.3_权限处置通知抽样与回顾.md) | 核实三轮增量的课堂回顾与两次正式抽样的真实参与者和评审轮换 |
| D08 | 部署与演示 / C/D | 部分就绪 | [WP-18_发布资产与干净环境验证.md](../Implementation/WP-18_发布资产与干净环境验证.md)、[WP-18_离线数据卷备份恢复.md](../Implementation/WP-18_离线数据卷备份恢复.md)、[WP-18_版本回滚演练.md](../Implementation/WP-18_版本回滚演练.md)、[答辩演示脚本.md](答辩演示脚本.md)、[smoke_release.py](../../deploy/smoke_release.py)、[v0.2.0.json](../../deploy/release-manifests/v0.2.0.json)、[v0.3.0.json](../../deploy/release-manifests/v0.3.0.json) | 按公开附件复核排练环境并填写真实排练版本卡 |
| D09 | AI 使用报告与台账 / D | 部分就绪 | [AI辅助工作记录.md](AI辅助工作记录.md)、[WP-12_规则沙箱与证据时间线.md](../Implementation/WP-12_规则沙箱与证据时间线.md)、[WP-14_告警认领与处置.md](../Implementation/WP-14_告警认领与处置.md)、[v0.3_权限处置通知抽样与回顾.md](../Iterations/v0.3_权限处置通知抽样与回顾.md) | 各成员补充实际使用及人工核验记录；导出后核对 2—3 页课程格式 |
| D10 | 贡献互评与答辩分工 / A/全员 | 待真人补充 | [贡献核验与真人待办.md](贡献核验与真人待办.md)、[答辩演示脚本.md](答辩演示脚本.md) | 真人填写主讲、有效 PR、分工和互评；实际排练及最终批准待完成 |

## 更新和复核

修改 `manifest.json` 后在仓库根目录执行：

```sh
python3 Documentation/Delivery/check_delivery.py --write
python3 Documentation/Delivery/check_delivery.py
```

清单必须包含唯一的十项交付物、有效状态及实际存在的仓库内文件。默认检查同时确认此索引与清单同步；失败返回非零状态。

每轮发布前重新核对源码、PR、CI、Release、测试环境及剩余风险。真人主讲、互评、评审、排练和放行只能在实际发生后填写。示例软件的公开版本与附件以 [GitHub Releases](https://github.com/Double-Cloth/NetSentinel/releases) 为准，课程验收在 #28 单独跟踪。

本轮 Codex 读取实际文件及 GitHub 记录生成索引。各源报告的环境、日期、测量范围和未完成项仍以原报告为准，不能把历史测试记作本轮执行。
