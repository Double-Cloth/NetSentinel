# WuAnTheShy 个人贡献核验材料

关联 #28，WP-19 / D10。核对日期：2026-12-18；源码基线：`eba5f44cd2993b75ac82e67eba7637e625c46769`。

本次通过 GitHub REST API 分页查询已关闭 PR，仅保留作者为 WuAnTheShy 且具有 `merged_at` 的记录。按编号排序，逐条查询 PR 详情和 Review。快照只保留公共元数据，不保存评论正文、凭据、会话或运行数据。

当前得到 8 个已合并 PR。课程有效性需要实际成员按贡献内容、独立交付和课程规则核对，不能直接把数量作为成绩或有效 PR 数。当前材料 PR 尚未合并，不在统计中。

| PR | 合并时间（北京时间） | 实际交付 | 最终 head 的批准记录 |
| --- | --- | --- | --- |
| [#88](https://github.com/Double-Cloth/NetSentinel/pull/88) | 2026-12-01 23:29 | feat: 修复跨批次窗口漏报并保留旧快照 (#18) | [Double-Cloth](https://github.com/Double-Cloth/NetSentinel/pull/88#pullrequestreview-6134407040) |
| [#91](https://github.com/Double-Cloth/NetSentinel/pull/91) | 2026-12-03 22:41 | feat: 增加离线数据卷备份与恢复工具 (#27) | [Double-Cloth](https://github.com/Double-Cloth/NetSentinel/pull/91#pullrequestreview-6171946706) |
| [#92](https://github.com/Double-Cloth/NetSentinel/pull/92) | 2026-12-04 13:55 | feat: 增加发布资产与干净环境核验 (#27) | [Double-Cloth](https://github.com/Double-Cloth/NetSentinel/pull/92#pullrequestreview-6184084005) |
| [#93](https://github.com/Double-Cloth/NetSentinel/pull/93) | 2026-12-04 13:50 | docs: 记录已验证镜像回滚演练 (#27) | [Double-Cloth](https://github.com/Double-Cloth/NetSentinel/pull/93#pullrequestreview-6174946879) |
| [#97](https://github.com/Double-Cloth/NetSentinel/pull/97) | 2026-12-04 14:56 | feat: 访客选择注册角色与管理员审核开关（#96） | [Double-Cloth](https://github.com/Double-Cloth/NetSentinel/pull/97#pullrequestreview-6184749077) |
| [#100](https://github.com/Double-Cloth/NetSentinel/pull/100) | 2026-12-08 12:12 | test: 建立 WP-17 十万事件八规则引擎性能基线 | [Double-Cloth](https://github.com/Double-Cloth/NetSentinel/pull/100#pullrequestreview-6234195467) |
| [#110](https://github.com/Double-Cloth/NetSentinel/pull/110) | 2026-12-12 11:40 | feat: 增加停机数据库迁移完整性核验 (#27) | [Double-Cloth](https://github.com/Double-Cloth/NetSentinel/pull/110#pullrequestreview-6310332042) |
| [#113](https://github.com/Double-Cloth/NetSentinel/pull/113) | 2026-12-14 23:50 | docs: 收录个人需求分析问题说明 (#28) | [DC2-lgtm](https://github.com/Double-Cloth/NetSentinel/pull/113#pullrequestreview-6334067152) |

## 统计口径与评审边界

- [原始元数据快照](WuAnTheShy_contributions.json)包含完整合并提交、最终 head 和历史 Review。只有同一评审账号最近的非 COMMENTED 状态为 APPROVED 且对应最终 head 时，才在上表列出批准记录；DISMISSED 不计入。
- GitHub 账号类型为 Bot 的评审和作者本人的 Review 已在采集时排除。账号 Review 是仓库事实，不能据此填入课堂评审、主讲或真人互评。
- PR #110 包含已失效的批准记录，快照完整保留；不能只搜索任意一条 APPROVED 就声称最终提交获批。
- #18 与 #27 已由后续验收关闭。本人承担的首次跨批次、部署工具与记录以本表 PR 为准；其他作者后续完成的轮转、正式发布验收和前端重构不计为本人实现。
- 代码增删量只作定位元数据，不作为实际工时、AI 参与比例或课程有效性评分。

## 与 AI 使用报告的对应

[个人 AI 使用报告源稿](WuAnTheShy_AI使用报告.md)及[三页 PDF 评审稿](WuAnTheShy_AI使用报告.pdf)说明实际辅助范围、两项纠偏案例与待本人确认的比例。历史验证见对应 PR；本次只执行材料、引用及生成文件检查，不把历史测试重记为本轮执行。

## 仍需本人和团队完成

- 本人逐项核对课程有效 PR 口径。目前八个合并记录尚不能证明满足至少十个有效 PR 的要求。
- 本人确认职责、AI 参与比例、接受或拒绝案例和报告真实性。
- 团队实际填写主讲、互评、抽样参加者、评审轮换、课堂回顾与答辩排练记录。
- 课程批准人填写最终评语、日期和签字。父任务 #28 保持进行中。

本材料由 Codex 辅助查询公开 GitHub 记录和生成，最终课程核验由实际成员负责。
