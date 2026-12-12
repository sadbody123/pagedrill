# PageDrill 配置

[预制 SQL 学习项目](LEARNING_PACKS.md)无需配置模型。普通设置保存在本机 SQLite 的 `app_meta`，云模型 API Key 保存到 Windows Credential Manager、macOS Keychain 或 Linux Secret Service。

## 模型与隐私

- `ollama`：设置模型名和本地地址，默认 `http://127.0.0.1:11434`。
- `openai-compatible` 需要设置可信的 HTTPS Base URL、模型名并单独保存 API Key。客户端会追加 `/chat/completions`，部分服务的根地址须含 `/v1`。仅在服务支持时选择 `reasoning_effort`，留空时不发送此选项。
- `generation_timeout_seconds` 控制每步生成与全部重试共用的时间预算。留空或 0 使用默认 180 秒，可设置 30–600 秒。用户取消优先。
- 无模型时仍可导入、索引和搜索，生成流程会显示配置入口。
- 云模型还要求资料库显式开启“允许云端处理”，并且只发送检索后的必要摘录。

全文检索使用 FTS5/BM25。完整词法排名预算为 200ms，宽查询超时后截取候选，再进行结果融合。Embedding 是可选增强，失败时回退词法搜索。

## OCR 与目录

`ocr_executable` 必须是绝对路径、普通文件且不是符号链接。开放目录 URL 必须为 HTTPS，并以 Ed25519 验签；资源需声明开放许可证、署名、大小和 SHA-256。

## 环境变量

- `COURSE_GENERATOR_DATA_DIR` 覆盖应用数据目录。默认沿用系统用户配置目录下的 `Course Generator`，原有 `course-generator.db` 可继续使用。
- `COURSE_GENERATOR_LEGACY_DIR` 指定旧数据库和文件所在目录，默认检查当前工作目录下的 `data/`。

这两个变量也可用于 CI 和沙箱构建，让 Wails 绑定生成阶段不访问真实用户目录。它们不保存 API Key。
