# 真实模型与浏览器移动验收

这两类验收使用原有 Go/Eino/SQLite 核心和 React/TypeScript 界面。浏览器、axe 和临时缩放扩展只用于测试，不增加应用运行服务。

## 真实模型（显式启用，消耗模型额度）

`frontend/e2e-live/fixtures/` 为本项目原创的四份 SQL 材料，采用 CC BY 4.0。测试仅上传这些材料；按 UI 明确启用必要摘录云处理。自动答案用于验证工程流程，不是人工教学审核或学习效果实验。

1. 执行 `npm run frontend:build`。
2. 在本机进程环境配置以下变量。不要将真实密钥写入脚本、仓库、命令参数或聊天记录：

   - `COURSE_GENERATOR_LIVE_ACCEPTANCE=1`
   - `COURSE_GENERATOR_DATA_DIR`：专用临时数据目录，不得是正常用户数据目录。
   - `COURSE_GENERATOR_ACCEPTANCE_BASE_URL`：OpenAI 兼容 API 根路径，客户端会附加 `/chat/completions`。部分服务需要以 `/v1` 结尾。
   - `COURSE_GENERATOR_ACCEPTANCE_MODEL`：可用模型名称。
   - `COURSE_GENERATOR_ACCEPTANCE_API_KEY`：已获授权服务的凭据，仅放在启动进程环境。
   - 可选 `COURSE_GENERATOR_ACCEPTANCE_REASONING_EFFORT`：空值不发送；服务支持时可设为 `low`、`medium`、`high` 或 `max`。
   - 可选 `COURSE_GENERATOR_ACCEPTANCE_TIMEOUT_SECONDS`：0／未设置使用 180 秒；非零范围 30–600 秒。每一步生成与其重试共用总时限，取消与更短的上游时限优先。

3. 执行 `go run ./cmd/acceptance-server`，监听 `127.0.0.1:17378`。该验收入口向同一业务核心注入只读进程凭据，不修改 Windows／系统凭据库。普通产品入口仍为 `cmd/server`。
4. 另一终端仅设置 `COURSE_GENERATOR_LIVE_ACCEPTANCE=1`，执行 `npm run frontend:e2e:live`。

测试覆盖真实上传、云授权、概念／标题／诊断／课程／本页练习生成、草稿刷新、提交回复丢失后的原答核对、阅读完成、ZIP 导出导入和未验证自检持久化。导入草稿的首题通过 UI 完成，其余前测／练习／后测自检通过真实 RPC 执行；七天复测核对到期字段与未到期门禁，不修改系统时间或伪称已经过七天。生成内容与参考答案始终保留 `unverified` 标识，不更新 BKT，不冒充独立能力验证。

调试后半段可设置 `COURSE_GENERATOR_LIVE_RESUME_COURSE` 为隔离数据中的已有课程 ID；证据会明确标记 `scope: resume-existing-course`。这种续验不能计作完整首次旅程；完整验收必须不设置该变量重新执行。

完整旅程通过后，执行 `npm run frontend:e2e:live:restart -- --capture`，只记录服务实例指纹；停止该进程，以同一数据目录重启，再执行 `npm run frontend:e2e:live:restart`。检查器要求指纹变化，并从全新浏览器上下文核对原答案只读、三个阶段记录、阅读位置、真实课程列表和历史页。输出在 `.cache/live-model-acceptance/`；不会把凭据或原答案写到日志。

输出在忽略版本控制的 `test-results/live/`：脱敏证据、测试截图、学习包草稿。默认关闭 trace，不记录服务凭据。不要直接发布整个运行目录；发布前仍需检查来源许可和生成内容。测试失败会真实失败，不自动使用 mock，也不在 CI 中默认运行。当前完整流程的基础等待上限为每个模型任务 360 秒、一般 UI 状态 180 秒，总测试上限 15 分钟。

## 浏览器移动模拟

安装 Playwright Chromium 和 WebKit 后执行 `npm run frontend:e2e:mobile`。独立配置启动临时数据目录与 `127.0.0.1:17379`，不复用个人资料。

验收使用触摸仿真和多个宽度／横屏、长内容与表格、弹窗焦点、axe 检查。Chromium 专属测试通过临时扩展调用 `chrome.tabs.setZoom(2)` 并核对实际布局视口；`deviceScaleFactor=2` 不算浏览器缩放。WebKit 不支持 Chrome 扩展，仅跳过该专属缩放用例。

axe 脚本缓存在 `.cache/mobile-tools/`，不进入应用依赖或生产 bundle。自动化检查不等同于完整 WCAG 合规审计。Windows WebKit 运行结果不能称为真机 Safari／iOS 验收；视口收缩也不能称为真实软键盘。

实体设备暂不可用，软键盘、TalkBack／VoiceOver／实际读屏、设备系统栏及输入法行为继续标为待验。
