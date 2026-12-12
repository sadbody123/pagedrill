> 历史桌面迁移记录。2026-10-23 起的新定位、评分规则与 Web 验收见 [开放学习项目验收](LEARNING_PROJECT_ACCEPTANCE.md)，以下历史 BKT 宣传不适用于新学习包。

# 全 Go 桌面迁移验收

本文件按已批准的完整迁移方案记录证据与剩余工作。CI 通过、文件存在或样本 JSON 合法，都不能单独证明整个迁移完成。以下记录更新于 2026-10-03。项目仍未达到可以打 `v1.0.0-beta.1` 标签的状态。

## 已有直接验证

| 范围 | 当前证据 | 验证边界 |
| --- | --- | --- |
| Go 桌面与 CLI | Wails 2.13.0 本机生产构建，产物 `--help` 返回 CLI 命令。原仓库候选构建 36375343388 三平台打包、CLI smoke、SBOM 和逐产物签名校验通过 | 仅记录迁移时的结果。PageDrill 新仓库需重新验证 |
| 类型协议 | React/TypeScript 类型检查、15 项 Vitest；Playwright 覆盖原件正文与页码；Wails 构建生成绑定 | 仍需持续检查手写前端协议与生成绑定的一致性 |
| 资料导入 | `internal/content/importer_test.go` 验证去重、索引、隐私授权和失败清理；Playwright 验证文件夹选择与取消 | 原生系统对话框的三平台手工验收仍需执行 |
| RAG | `internal/retrieval/retriever_test.go` 验证证据不足门禁、定位和向量排序 | 多格式真实语料中的召回质量和概念覆盖仍需黄金集验收 |
| 自适应规则 | `internal/domain` 验证 BKT、0.80 置信度、0.90/两次证据跳页、混合页面和强制加入规则；`internal/appcore` 的全掌握旅程验证预留页、手动恢复、PPTX 版本与页边界延迟 | 使用 fake model 和历史掌握度设置；还需实际模型和只通过答题自然达到门槛的旅程 |
| 学习流程恢复 | `TestDiscoveryResumeAfterRestartPreservesAdaptiveProgress` 真实 SQLite 关闭重开；Playwright 验证历史入口、已答题排除和课程生成独立重试 | 浏览器测试使用 Wails 模拟绑定；尚需原生完整旅程 |
| 题型输入 | 前测与课中练习共用五题型输入；12 项前端单元测试及 Playwright 的多选、判断、数值、简答传参流程通过；直接打开课程页不再无限渲染 | 后端生成题目与实际模型评分结果仍需原生端到端验证 |
| 模型与任务 | Eino 取消、证据校验、题数限制和 checkpoint 测试；任务取消、心跳、blocked 重试测试 | 四条工作流的超时、重试、故障组合与整进程终止恢复仍需更完整覆盖 |
| 课程/PPTX | fake model 旅程生成 PPTX；`TestWriteSeparatesLongTextFormulaImageAndSource` 检查长中英文、公式、来源栏与图片区域不相交；旅程断言旧 PPTX `stale=1`，生成失败后可再次加入概念重试 | 仍用 SQL 设置掌握度触发跳页；LibreOffice 像素检查仍只覆盖 CI 中的基础样张，不是本机三平台渲染 |
| 备份 | 导出恢复、pending 恢复和缺失成员拒绝测试；CLI JSON 覆盖 export 成功、import 成功和缺失文件失败 | 超大库、异常终止与跨平台恢复仍需验证 |
| 旧库迁移 | 合成的 `92465fd` schema 覆盖题目、作答、尝试和选课进度；用户关联且无进度的选课被计数后跳过；空库、重复题目、损坏 JSON、缺文件、重复启动均回滚或保持幂等，原库 SHA-256 不变 | 仓库里没有一份真实旧生产库副本，因此还不能证明历史现场数据的每列兼容 |
| 性能 | 本机安装包 `doctor` 冷启动 0.101 秒，桌面窗口 0.758 秒出现；CI 冷启动和十万单元暖查询测试 | Core 初始化测试仍不等于其他系统的界面首屏 |

## 必须继续完成

| 原计划要求 | 当前缺口 | 完成所需证据 |
| --- | --- | --- |
| 冻结旧 Python 行为并导出七类黄金样本 | `testdata/golden/python_behavior.json` 由 `92465fd` 的 Python 代码实际算出。Go 测试对照了 BKT 与猜测概率，并记录掌握度证据数和简答评分的有意差异 | 模型生成的标题和课程正文不是确定性输出，不纳入逐字对照 |
| 真实旧生产库副本 | 仓库没有私人生产库。`testdata/legacy/python-92465fd` 由该提交的 SQLAlchemy 模型与 `storage.init_db` 生成。迁移测试已通过并保持原库哈希 | 这不是某一位学生的历史现场副本 |
| 不可信文件的长时间 fuzz | 种子覆盖压缩炸弹、过多条目、路径穿越、XML 实体、损坏归档、超大文本和取消；本机 PDF 与 OOXML fuzz 各 20 秒通过，CI 在 Linux 上再各跑 20 秒 | 不把无限时长 fuzz 当作 beta 阻塞项 |
| 原件视觉预览 | 并排阅读展示完整解析正文和原始页码/幻灯片号；“打开原件”打开已保存文件并在界面标出定位 | 不引入 CGO PDF 渲染。系统查看器能否跳到该页取决于本机程序，应用内保证的是页码和该页文本 |
| 字体与可访问降级 | LXGW WenKai Screen 与 JetBrains Mono 随前端打包，OFL 1.1 许可证在 `frontend/src/assets/fonts/`；概念图列表、键盘和 reduced-motion 已有覆盖 | 三平台离线渲染、屏幕阅读器、缩放和低性能设备仍需手工检查 |
| 开放目录的原生窗口 | `TestSyncCatalogImportsSignedOpenResource` 把签名清单导入资料库；目录测试覆盖 HTTPS、许可证、大小不符、取消后重试 | 还没有在安装包里用系统窗口完成一次同步 |
| 安装包 CLI 与三平台界面 | 本机 `build/bin/course-generator.exe` 已通过 `TestPackagedCLI`。`doctor` 冷启动 0.101 秒，窗口标题 Course Generator 在 0.758 秒出现。CI 在 Windows、macOS、Linux 上对安装包执行 `doctor`，超过 3 秒即失败 | 这台 Windows 电脑不能启动 macOS 或 Linux 桌面窗口。那两个系统的界面首屏仍以 CI 的进程冷启动为准 |
| 发行交付 | 三平台候选安装包和签名 bundle 已由 CI 上传并逐产物核验，但尚未公开 beta | 下载候选产物独立核验、三平台 GUI 启动与完整操作、tag 发布时 SHA-256 和构建证明验收 |
| v1.0.0 稳定版 | 尚未具备完整 beta 验收与稳定观察证据 | beta 完整验收、问题修复和稳定性证据后再发布，不以 CI 绿色代替稳定性判断 |

## 执行顺序

Python 行为对照、旧库结构迁移、本机 Windows 安装包 CLI 和窗口启动已经记录。macOS 与 Linux 的界面窗口无法在这台电脑上打开。公开 beta 标签仍不在本次范围内。只有发行验收表里的剩余项完成之后，才能宣称完整迁移结束。
