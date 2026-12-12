# 统一核心与本地 Web

Go 1.26、Eino、modernc SQLite/FTS5 是唯一业务核心；React/TypeScript/Vite 负责呈现。Node 只在构建和前端测试中使用，Python 仅保留历史迁移对照。无 Node/Python 服务、Redis、多租户或新增数据库。

```text
浏览器 → loopback HTTP + SSE → appcore / learningpack → SQLite
CLI ───────────────────────────┘                        │
Wails 兼容入口 → 原有 appcore                            │
                           同一二进制 sql-worker ← 合成练习数据
```

`cmd/server` 不依赖 Wails 原生窗口；前端编译产物嵌入 `frontend` Go 包。开发时先 `npm run frontend:build`，再 `go run ./cmd/server`；修改界面后重新构建与启动。直接启动 Vite 不会得到自动 mock，也不是主验收入口。桌面入口保留原功能，新学习包界面以 Web 验收。

## 契约

`internal/httpapi.Server.Methods` 是显式方法白名单。`go run ./cmd/apigen` 从方法签名生成 `docs/openapi.json`，再使用同一 schema 生成 `frontend/src/api/generated.ts`。新增 Web 界面调用生成的 `rpc` 客户端，不手写第二份测评 DTO。旧 Wails 页面继续经过兼容适配器及既有类型；后续变更必须以 HTTP 契约为准，不再增加 Wails 专属功能。

JSON 方法使用 `POST /api/rpc/{operation}`，body 为 `{ "args": [...] }`。SSE `/api/events` 发出 `job.progress/completed/failed/cancelled`；队列操作还查询持久化 `/api/jobs/{id}`，避免快速完成、丢事件或重连造成永久等待。资料探索、前测生成、课程生成、页练习仍使用现有队列/checkpoint/取消/重试。浏览器资料上传完成后同步导入，尚未改为可恢复上传会话。

上传只接受 HTTP 文件流，返回服务端生成的临时 ID；客户端无法传任意服务器路径。原件/PPTX/学习包/个人记录使用下载接口。备份恢复仍通过 CLI 或兼容桌面操作，Web 不暴露任意备份路径和进程退出。

上传以独立随机目录保留安全原文件名，来源标题可识别；同名文件互不覆盖。临时 ID 被一次性领取，导入成功／失败及上传批次回滚都会清理对应文件和空目录。

聊天生成默认总时限 180 秒，涵盖请求、响应体和重试；设置页可选 30–600 秒，上游取消和更短时限优先。OpenAI 兼容服务可显式选择 `reasoning_effort`，留空不发送；Ollama 不接收此参数。两个聊天工作流入口共用同一配置构造。实测与自动验收见 [真实模型验收说明](LIVE_MODEL_ACCEPTANCE.md)。

## 本地访问边界

默认 `127.0.0.1:17373`，只允许显式回环 IP。严格校验 Host、Origin 与跨站 Fetch Metadata；会话 cookie 为 HttpOnly/SameSite=Strict，修改请求还需匹配随机 CSRF token；不设置 CORS。前端禁止外部脚本与内嵌框架。不能直接部署到公网；不支持反向代理、远程账户或多人访问。

其他本机程序仍可访问服务，这不是本机不同 OS 用户之间的授权隔离。不要把监听地址改成 `0.0.0.0` 或公开端口。服务返回 401 后客户端重新建立会话，历史任务通过数据库恢复。

## 状态与迁移

迁移 006 为旧回答增加 `legacy-unverified` 标记，保留原答案、分数与历史掌握度。新的模型题只提供 `draft-match-v1 / unverified` 反馈，不把题目生成置信度当作答题置信度；不再据此更新 BKT。旧 BKT 路线仍作为兼容历史实验保留，不能当作新学习包的验证结果。

学习包按内容哈希隔离数据；每题由“包哈希 + 题目 ID”确定不可变题目版本，另存评分器版本、答案、提示、耗时和时间。每个包版本的每个阶段只保留一次正式作答，重复请求幂等。练习试运行不计分、不改变验证状态。后测完成写入七天到期时间；下次打开查询到期列表，不添加调度服务。

数据目录可通过 `COURSE_GENERATOR_DATA_DIR` 指定；默认继续使用现有应用目录。生产升级前可用现有 `backup export` 备份。`pack` 操作与 Web 使用相同目录、数据库和核心，不自动迁移私人记录到学习包。

## 验证命令

```sh
npm run api:generate
npm run frontend:typecheck
npm run frontend:test
npm run frontend:build
go test ./...
go vet ./...
npm run frontend:e2e:http
npm run frontend:e2e
```

HTTP 浏览器测试启动真实 Go 服务、真实 SQLite 和真实 SQL 子进程，无模型密钥；旧浏览器测试保留显式 Wails mock，仅表示兼容交互测试。定时规则用可注入时钟做后端测试，不能据此宣称已经观察到真人七天留存。
