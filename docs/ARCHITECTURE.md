# 架构

## 设计目标

PageDrill 将 [React 与 TypeScript 界面](../frontend/src/)编译并嵌入本地 Go 程序。Web 与 CLI 共用学习包、测评、资料检索、模型工作流和持久化。Wails 沿用同一核心的旧课程能力。内置 SQL 项目可独立运行，资料生成才需要模型。

```mermaid
flowchart LR
  UI["React + TypeScript"] --> Web["本地 HTTP、OpenAPI 客户端、SSE"]
  Web --> Use["appcore"]
  Web --> Pack["learningpack"]
  CLI["CLI"] --> Use
  CLI --> Pack
  Bind["Wails 兼容入口"] --> Use
  Use --> Domain["domain · 课程规则与草稿反馈"]
  Use --> Flow["Eino compose · 概念、标题、诊断、课程"]
  Flow --> Model["Ollama / OpenAI-compatible"]
  Use --> RAG["content + retrieval"]
  RAG --> DB["SQLite WAL + FTS5"]
  Pack --> DB
  Pack --> Worker["短命 sql-worker · 独立 SQLite 内存库"]
  Use --> PPTX["纯 Go OOXML"]
  Use --> Job["可恢复任务队列"]
```

## 模块边界

- `internal/learningpack` 管理内容哈希、版本、审核、四阶段任务、评分记录和七天复测到期查询。SQL 评分进程只接收合成练习表和查询，详见[评分边界](LEARNING_PACKS.md)。
- `internal/httpapi` 管理回环监听、会话检查、RPC 白名单、文件上传下载和任务事件。
- `internal/domain` 负责旧课程业务规则、BKT 兼容和模型草稿反馈。
- `internal/appcore`：事务和用例编排；保证证据门禁、幂等提交、路线版本和 artifact 状态一致。
- `internal/content`：文件复制、SHA-256 去重、PDF/OOXML/文本解析。
- `internal/retrieval`：FTS5/BM25、可选向量召回接口与 RRF。
- `internal/workflow`、`internal/model` 使用 Eino 强类型图、结构化 JSON 校验和可恢复检查点。每步生成与重试共享默认 180 秒预算，支持取消。
- `internal/store`：CGO-free SQLite、Goose 嵌入迁移、FTS5、任务记录和工作流 checkpoint。
- `internal/catalog`、`internal/ocr`：签名开放目录和可选 OCR v1 插件。
- `internal/pptx`：16:9、文本可编辑、证据图片可嵌入的 OOXML。
- `frontend/src` 通过[生成客户端](../frontend/src/api/generated.ts)调用 Go 接口，保留 Wails 兼容适配层。

## 关键不变量

1. 证据不足不生成课程。
2. 云端处理资料须先获得对应资料库授权。生成请求只使用与任务相关的资料摘录。
3. 模型生成的诊断和页练习保存为 `unverified`，不更新 BKT。学习包按题目版本、评分器和辅助使用情况分别记录结果，模型生成的自检不计入独立通过。
4. 路线只在完成当前页时修订；已完成页不消失，混合概念页只要含未掌握概念就保留。
5. 路线修订会增加 plan revision，将旧 PPTX 标记为 stale，并在页面边界生成新版本。
6. 迁移和备份都校验数据库与文件，不静默丢数据。
7. 宽 FTS 查询的完整排名预算为 200ms，超时后退化为确定性候选截取，再交给 RRF/向量层融合。

探索会话通过 `discovery_concepts` 绑定本次概念集。页级练习和学习包后测各自保存，旧课程路线在 `CompletePage` 时重算。持久任务在模型节点后写入 checkpoint，重启后可跳过已成功的模型调用。任务完成、失败或取消后删除中间状态。

## 数据目录

为兼容旧版，默认数据目录继续使用系统用户配置目录下的 `Course Generator`。数据库为 `course-generator.db`，资料与产物保存在 `sources/` 和 `artifacts/`，日志在 `logs/`，旧库迁移备份在 `legacy-backup/`。API Key 由系统凭据库保管。切换数据目录前请阅读[备份与恢复](OPERATIONS.md)。
