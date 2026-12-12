# 故障排查

## 网页打不开或显示前端资源缺失

按[构建与启动](DEPLOYMENT.md)执行 `npm ci` 和 `npm run web:build`，再启动生成的 Web 程序。请访问终端实际输出的回环地址。开发时仅运行 Vite 不能提供学习接口。若默认端口被占用，可在启动命令后加 `serve --addr 127.0.0.1:17380`。

## 可以导入但不能生成

在程序目录运行 `.\server.exe doctor`（Windows）或 `./server doctor`（macOS、Linux）。检查[模型地址与授权](CONFIGURATION.md)。云端生成需要单独保存密钥和开启当前资料库的云处理权限。若收到 HTTP 404，请核对服务端是否要求 Base URL 以 `/v1` 结尾。内置 SQL 学习和评分仍可离线使用。

## 证据不足

检索到的材料不足以支持目标时，程序会暂停生成。请补充资料、缩小目标或使用更具体的关键词。

## OCR required

该 PDF 页文本层过少或质量低。配置符合 OCR v1 协议的插件后重新导入；没有插件时页面不会被静默忽略。

## 导入失败

支持 PDF、PPTX、DOCX、Markdown 和 UTF-8 TXT。路径穿越、压缩炸弹、损坏 OOXML、超大文件和符号链接会被拒绝，请查看 JSONL 错误码。

## 已通过前测却仍要练习

默认 SQL 项目仍待人工审核，按完整路线安排练习。已由本机审核的包还需每项技能的两道前测均独立通过、先修技能满足条件，才会跳过对应练习。模型生成的自检只记录为待验证。详见[学习包规则](LEARNING_PACKS.md)。

旧课程在页面完成时重算后续路线，也可以在学习地图主动恢复概念。

## PPTX 过期或迁移失败

路线修订会把旧 PPTX 标为 stale，章节结束后生成新版本。迁移失败时不要删除旧库；检查 `legacy-backup/` 和日志，修复后重试。

## Wails 构建无法访问用户目录

绑定生成会初始化应用。将 `COURSE_GENERATOR_DATA_DIR` 和 `COURSE_GENERATOR_LEGACY_DIR` 指向仓库内 `.cache` 目录后重试。Windows 生成安装器还需要 `makensis`；GitHub Release 工作流会显式安装 NSIS。

## 长任务中断

正常退出、崩溃或系统重启后，遗留 `running` 任务会重新排队，并从 Eino checkpoint 继续。主动取消是终态，会删除 checkpoint；重新操作会创建新的任务。
