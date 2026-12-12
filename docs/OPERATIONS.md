# PageDrill 备份与运维

## 健康检查

在[构建](DEPLOYMENT.md)后的程序目录执行 `.\server.exe doctor`（Windows）或 `./server doctor`（macOS、Linux），查看版本、数据目录、SQLite/FTS5 和模型状态。该命令不会触发课程生成。桌面兼容程序 `pagedrill` 也接受相同的 CLI 参数。

## 备份恢复

学习包用于分享内容，个人记录包含作答，完整备份还包含数据库与资料。请将备份保存在私密目录，避免上传到仓库。

停止 Web 服务并退出桌面程序，保持相同的 `COURSE_GENERATOR_DATA_DIR` 配置。选择下面需要的操作。**导入将替换当前数据**，请先把现有数据导出到另一个文件。

| 操作 | Windows PowerShell | macOS / Linux |
| --- | --- | --- |
| 导出 | `.\server.exe backup export --file course-generator.cgbak` | `./server backup export --file course-generator.cgbak` |
| 恢复 | `.\server.exe backup import --file course-generator.cgbak` | `./server backup import --file course-generator.cgbak` |

导出执行 WAL checkpoint 与 SQLite `VACUUM INTO`，再打包数据库和资料。桌面端导入先完整恢复到隔离目录并验证，保存为 pending 备份，下次启动原子应用；CLI 离线导入时应退出桌面应用。恢复会拒绝缺失成员、重复成员、哈希/大小不符和路径穿越，并在替换前保留 `.previous`。

## 任务与迁移

应用启动时把遗留 `running` 任务恢复为 `queued`，处理器必须幂等。探索、前测、课程和练习还会使用 `workflow_checkpoints` 保存 Eino 模型节点输出，进程中断后从断点继续。缺少模型、API Key、云处理授权或足够证据时任务进入 `blocked` 并保留 checkpoint；修复前置条件后可用同一任务 ID 重试。任务完成、失败或取消后清理 checkpoint。进度事件每 400ms 发送一次心跳。

旧数据首次迁移会先备份，再在隔离目录暂存文件、事务映射、重算摘录 SHA-256、重写路径并核对表计数、JSON、文件哈希和外键；完成标记防止重复导入。校验或提交失败时删除暂存文件，旧库和新库事务保持不变。
