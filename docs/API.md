# PageDrill 接口

## 本地 Web

按[启动说明](DEPLOYMENT.md)运行 Go 服务，默认监听 `127.0.0.1:17373`。浏览器使用同源会话，写请求携带 `X-CSRF-Token`。新增 RPC 在 [Go 白名单](../internal/httpapi/server.go)注册，执行 `npm run api:generate` 生成 [OpenAPI](openapi.json) 和 [TypeScript 客户端](../frontend/src/api/generated.ts)。

| 接口 | 作用 |
| --- | --- |
| `GET /api/session` | 建立本机会话并返回请求令牌 |
| `POST /api/rpc/{operation}` | 按契约提交 `{"args":[...]}`，例如 `ListPackages`、`StartAssessment`、`SubmitAssessment`、`PackageProgress`、`DueReviews` |
| `GET /api/events` 和 `GET /api/jobs/{id}` | 用 SSE 接收进度事件，按 ID 复查持久化任务 |
| `POST /api/upload` | 上传本地文件后取得一次性 ID，交给 `ImportSources` 同步导入 |
| `POST /api/packages/import` | 上传学习包 ZIP 或 JSON，校验结构和内容哈希 |
| `GET /api/packages/export/{hash}` | 下载学习包，包含参考答案与练习数据 |
| `GET /api/courses/export/{id}` | 将生成课程导出为待验证的草稿包 |
| `GET /api/progress/export/{hash}` | 单独下载包含个人回答与时间的学习记录 |

服务端只接受浏览器上传文件后获得的临时 ID，拒绝直接传入本机文件路径。完整备份和恢复由[本地 CLI](OPERATIONS.md)或兼容桌面程序执行。会话、上传与长任务处理见[本地 Web](LOCAL_WEB.md)。

## Wails 兼容服务

| 服务 | 主要方法 | 用途 |
| --- | --- | --- |
| `App` | `Bootstrap/ChooseSources/ChooseSourceFolder/ResumeDiscovery/ListDiscoveries/OpenDocument/OpenCoursePPTX/RetryJob` | 启动状态、系统原生文件操作、探索恢复与阻塞任务重试 |
| `Library` | `List/Create/SetCloudProcessing/Choose/ChooseFolder/Import/SyncCatalog` | 本地资料、逐库云处理授权与签名开放目录 |
| `Discovery` | `Start/Queue/Resume` | 概念抽取、标题候选和持久化进度恢复 |
| `Diagnostic` | `Start/Queue/Submit` | 自适应前测与幂等答题 |
| `Course` | `Generate/Queue/Get/List` | 个性化课程与 PPTX |
| `Learning` | `Map/ForceConcept/StartPractice/QueuePractice/SubmitPractice/CompletePage` | 掌握度、页级练习、主动恢复与页边界路线修订 |
| `History` | `Courses/Discoveries` | 本机课程与探索历史 |
| `Settings` | `Get/Save/SaveAPIKey/HasAPIKey/CheckForUpdates/OpenSourcePage` | 模型、插件、版本与开源许可入口 |
| `Backup` | `Export/Import` | 一致性备份与隔离验证恢复 |

## 任务和课程恢复

探索、诊断、课程生成和页练习统一调用 `Queue*` 方法。长任务事件为 `job.progress`、`job.completed`、`job.failed`、`job.cancelled`。事件包含任务 `id`，完成事件含 `result`，失败事件含 `status/error`。其中 `status=blocked` 表示等待补资料、配置模型或授权云处理。`Bootstrap` 返回正在执行的 `active_jobs` 和用于诊断的 `recent_jobs`。

任务状态为 `queued/running/blocked/failed/completed/cancelled`。应用启动时将遗留 `running` 恢复为 `queued`，Eino 模型节点输出通过 SQLite checkpoint 续跑；`blocked` 保留 checkpoint，调用 `RetryJob` 后以同一任务 ID 续跑，完成、失败或取消时清理中间 checkpoint。公共时间字段均为 RFC3339 字符串。

模型生成的诊断与页级练习校验题目归属、概念 ID 和证据白名单。重复提交返回原结果。草稿反馈标为 `unverified`，不会更新 BKT。`CompletePage` 在页面边界重算旧课程后续路线，并在需要时生成对应版本的 PPTX。

`ResumeDiscovery(id)` 只读本地记录，返回 `session/selected_title_id/duration_minutes/diagnostic/course_id`，不会重新调用模型。诊断按原题目顺序返回 `answered_item_ids` 和 `pending_item_ids`。历史页可恢复标题选择、未答诊断或待生成课程。课程生成失败后可独立重试，无需再次提交诊断答案。

`SetLibraryCloudProcessing(id, allowed)` 是逐资料库隐私门禁。新资料库默认关闭；开启时后台补齐尚未生成的云 Embedding，关闭后检索查询和生成请求均不再向云模型发送该资料库摘录。

## CLI

Web 程序和兼容桌面程序共用 CLI。以下以 `server` 代指本机 Web 程序路径，桌面程序可换用 `pagedrill`。Windows 命令需带 `.exe` 后缀。更多学习任务示例见[学习包指南](LEARNING_PACKS.md)。

```text
server doctor
server serve --addr 127.0.0.1:17373
server pack check examples/sql-foundations
server learn list
server learn due
server import --library ID FILE...
server catalog sync --url URL --public-key BASE64
server generate --library ID --goal "学习目标"
server generate --session SESSION_ID --diagnostic DIAGNOSTIC_ID
server backup export --file backup.cgbak
server backup import --file backup.cgbak
```

第一种 `generate` 返回概念图和三个标题候选；第二种在前测已完成后返回最终课程与 PPTX。成功和失败均输出 JSON，失败结构与桌面端 `AppError` 一致。

## OCR 插件协议

应用以 `--course-generator-ocr-v1` 启动配置的绝对路径可执行文件，stdin 输入 `{"protocol":"course-generator-ocr/v1","path":"...","pages":[2,5]}`，stdout 返回 `{"pages":[{"page":2,"text":"...","heading":"...","confidence":0.97}]}`。输出上限 8 MiB；未知字段、重复页、越界置信度或非请求页都会被拒绝。插件失败时页面保持 `ocr_required`。
