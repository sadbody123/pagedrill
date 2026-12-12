# 迁移黄金样本

这些 JSON 固化 `origin/main` 旧 Python 标题/课程合同中仍需保留的行为，并记录其 Go 桌面版映射。它们不是演示数据：字段变化必须同时更新迁移代码、合同测试和变更说明。

- `titles.json`：三标题、分数、理由和选中态。
- `rag.json`：检索覆盖门禁与页级来源。
- `course.json`：个性化路线、混合概念页和来源绑定。
- `assessment.json`：题型、答案、置信评分和公开去答案视图。
- `bkt.json`：BKT 参数、掌握阈值与跳页证据门槛。
- `pptx.json`：可编辑 16:9 OOXML 与诊断摘要要求。
- `protocol.json`：旧 WebSocket/REST 意图到 Wails 类型服务的迁移映射。
- `python_behavior.json`：由 `92465fd` 的 Python `mastery.py` 与 `grading.py` 实际运行得到。Go 必须复现 BKT 与猜测概率；掌握度证据数和简答评分的差异写在文件的 `intentional_differences`。
