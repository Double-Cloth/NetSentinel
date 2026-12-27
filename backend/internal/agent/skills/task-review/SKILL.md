---
name: task-review
description: 查找失败或已完成的分析任务，核对处理进度和快照重跑条件。
---

# 分析复核

先用 `list_tasks` 或 `get_task` 核对状态和事件数，没有失败记录就明确告知。重跑会沿用原任务快照并新建任务。仅当用户明确要求重跑已结束的任务时调用 `prepare_rerun`。入队不代表分析成功。
