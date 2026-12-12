# PageDrill 变更日志

本项目遵循 [Semantic Versioning](https://semver.org/lang/zh-CN/) 与 [Keep a Changelog](https://keepachangelog.com/zh-CN/1.1.0/)。

## [Unreleased]

### 当前预览

- 项目更名为 PageDrill。主入口为[本地 Web](docs/DEPLOYMENT.md)，与 CLI 共用 Go、Eino 和 SQLite 核心。Wails 继续支持旧课程，原数据目录、系统凭据和备份格式保持兼容。
- 内置 SQL 项目覆盖六项技能和 30 道任务，可离线完成前测、练习、独立后测和到期复测。学习包与个人记录分开导出，便于修改内容、复核评分和分享。
- 浏览器支持资料上传、逐库云处理授权、课程草稿生成和学习包导入。模型生成的诊断、页练习与自检成绩保留为待验证，不据此跳过学习内容。
- 增加真实 Go HTTP 学习流程、移动浏览器模拟和可选的真实模型验收。保留测试范围和待验证事项，见[验收记录](docs/LEARNING_PROJECT_ACCEPTANCE.md)。

## 历史桌面迁移

以下条目记录更名前的实现过程。旧版 Wails、BKT 和发布流程的描述仅适用于当时版本。

- 补入受版本控制的 Linux DEB/AppImage 配置和应用图标，新增候选安装包构建入口。更新 Browserslist、Vitest 等补丁后，当时的依赖审计通过。

### Added

- 文件夹原生选择入口；探索历史、前测待答题恢复和课程生成独立重试，重启不会重复答题或改变掌握度。
- 前测与课中练习共用单选、多选、判断、数值、简答输入；修复直接打开课程页时的无限渲染。
- Wails 2.13.0 单进程桌面应用和同一可执行文件的 CLI。
- CGO-free SQLite、WAL、FTS5、Goose 嵌入迁移和可恢复任务队列；外部前置条件不足时持久化为 `blocked`，保留 checkpoint 并支持原任务重试。
- PDF、PPTX、DOCX、Markdown、TXT 导入，SHA-256 去重和 OCR v1 插件协议。
- 签名开放目录、BM25/RRF 证据检索和证据覆盖门禁。
- Eino `v0.9.13` 概念、标题、诊断、课程四条强类型模型工作流，以及 SQLite 节点级 checkpoint。
- BKT 掌握度、自适应前测、智能跳页、主动恢复概念和页边界路线修订。
- 全掌握路线仍保存有来源的预留学习页；手动恢复概念时，若没有当前页可完成则立即重算路线并生成新版 PPTX。PPTX 生成失败后可以再次加入概念重试。
- 旧版测评题目、作答、尝试和含进度的选课记录迁入本地档案；只有用户关联的选课计入报告后跳过。
- 中英文、乱码和扫描 PDF，以及 PPTX/DOCX 表格、公式、备注和图片的解析断言。
- 学习页并排阅读展示完整解析正文和原始页码；打开原件时界面标出定位。
- 随包离线字体 LXGW WenKai Screen 与 JetBrains Mono，许可证为 SIL OFL 1.1。
- 用 `92465fd` 的 Python 实现导出 BKT、评分和一份完整旧库，并对照当前 Go 行为。
- 证据约束的页级动态练习、路线后测入口与幂等 BKT 更新。
- 纯 Go 16:9 可编辑 PPTX、证据图片关系、路线修订后重新生成、备份恢复和旧数据自动迁移。
- 概念地图 A：探索、学习地图、资料库、历史、设置和三栏学习播放器。
- Windows、macOS、Linux CI；Playwright 双视口、性能与 LibreOffice 渲染门禁；发布 EXE/NSIS、App ZIP/DMG、DEB/AppImage、SHA-256、SPDX SBOM 和构建证明。
- JSON CLI 双生成模式、手动版本检查、10 MiB JSONL 日志轮转和前端依赖零高危审计门禁。
- 逐资料库云处理授权开关；开启后后台补齐向量索引，关闭后立即停止新的云端摘录请求。

### Changed

- 发布工作流在 Go 测试前构建前端，保证全新 checkout 中存在 Wails 内嵌资源。
- 修复 NSIS 编译器 PATH 与 Linux 图标尺寸；个人私有仓库导出官方签名 provenance bundle，逐产物校验后再上传。
- 产品定位改为单设备、单学习者的自主学习探索工具。
- 前端仅通过 Wails 类型服务调用 Go，不再依赖 REST 或 WebSocket。
- 项目许可证统一为 `AGPL-3.0-only`。
- README 和全部维护文档改为本地桌面架构。
- 公共 DTO 时间统一为 RFC3339 字符串，Wails 生成绑定不再产生日期 `any`。

### Removed

- Python、FastAPI、LangGraph、SQLAlchemy、Celery 与旧测试运行时。
- PostgreSQL、Redis、OIDC、多租户、教师/管理员和 Docker 服务。
- Node PPTX 运行时与旧版 REST/WebSocket 协议。

## 历史里程碑

- 2026-07-13：从标题 Agent 扩展为含 RAG、测评和 PPTX 的课程平台原型。
- 2026-05-06：完成多阶段标题生成和会话历史流程。

[Unreleased]: https://github.com/sadbody123/pagedrill/commits/main/
