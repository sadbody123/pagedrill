# 日志

日志写入 `<data-dir>/logs/course-generator.jsonl`，每行一个 JSON 事件，文件权限尽可能限制为当前用户。单文件达到 10 MiB 后轮转，最多保留 3 个历史文件。

建议字段包括 `time`、`level`、`msg`、`version`、`job_id`、`stage`、实体 ID、耗时和稳定错误码。迁移、解析、OCR、目录校验、模型每次重试、checkpoint 清理、PPTX 和任务恢复失败必须可观测。解析失败记录稳定错误类别，不记录原始正文或远端响应体。

禁止记录 API Key、Authorization header、完整模型提示、完整资料正文、学生原始答案和系统凭据。可降级行为应记录 warning，不能静默吞错。提交问题前仍需检查日志里的本机路径和文件名。
