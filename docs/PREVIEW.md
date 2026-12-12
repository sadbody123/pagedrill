# PageDrill 技术预览

2026-12-12 · Windows · 本地 Web 与 CLI

这次预览面向想在本机试做 SQL、修改题目和复用学习包的人。完整工作流请从 [README](../README.md) 启动。默认不需要账号、模型或私人资料。下载源码构建即可使用，GitHub 公开的是项目源码。

## 可以复现的检查

| 检查 | 覆盖范围 |
| --- | --- |
| `npm ci`、`npm run web:build` | React、TypeScript 和 Vite 构建静态界面，Go 将资源嵌入单个本地程序 |
| `server pack check examples/sql-foundations` | SQL 1.0.1 的 30 道参考查询，每道使用两套数据 |
| `go test ./...`、`go vet ./...` | 36 个常见 SQL 错答、旧记录保留、数据库迁移、导入冲突、超时、来源和模型异常 |
| `npm run frontend:typecheck`、`npm run frontend:test` | 类型检查和 25 项前端单测 |
| `npm run frontend:e2e:http` | 5 项真实 Go HTTP 集成测试，包括 SQL 子进程、草稿恢复、答题、后测、导出导入、资料上传及断线处理 |
| `npm run frontend:e2e:mobile` | Chromium 和 WebKit 触控模拟，各 10 个界面状态、5 个视口。Chromium 的原生 200% 缩放检查在 WebKit 跳过 |
| `npm run frontend:e2e` | 17 项兼容界面测试，使用显式 Wails 绑定夹具 |

普通浏览器回归把图片写在测试输出目录。仅在需要更新公开截图时，先设置 `PAGEDRILL_UPDATE_SCREENSHOTS=1` 再运行 HTTP 测试。提交前检查截图和数据来源。

## 这次改了什么

- [首页](images/ui-real-projects.png) 和 [手机首页](images/ui-real-projects-mobile.png) 使用纸白背景、深色主按钮和原创书页线稿。四个阶段分别标明开放条件、进度与完成状态。只在已有作答阶段直接跳入题目，前一阶段完成后先显示下一步。
- [作答页](images/ui-real-first-task.png) 和 [手机作答](images/ui-real-mobile-answer.png) 关闭代码连字，保留 SQL 运算符的原始字符。正式提交、提示和试运行都有文字说明。辅助信息与错误提示不用颜色单独传达。
- [学习记录](images/ui-real-learning-records.png) 区分独立通过、辅助后通过、待验证与待复查。生成题不参与独立通过计数。
- SQL 1.0.0 的部分样本允许边界条件写错或固定团队编号的查询通过。1.0.1 的第二套数据更换了团队编号映射，补入边界分数、零、空值、并列与不同插入顺序。可检查[反例与升级测试](../internal/learningpack/flagship_test.go)。旧作答保留在原包版本中，不重判。若本机已有同名同版本但内容不同的自定义包，启动时保留本机内容并记录警告。
- 设计参考包括 [Geist 的中性色层次](https://vercel.com/geist/colors) 和 [Carbon 的界面与阅读排版](https://carbondesignsystem.com/elements/typography/overview/)。界面不需要外部字体服务。

## 真实模型与重启

12 月 12 日使用四份原创 SQL Markdown 资料和已配置的 glm-5.3-flash 完成[全流程复测](evidence/preview-2026-12-12.json)，耗时 166.09 秒。第一次前测输出格式不合格，自动重试后完成。共生成 10 个概念、3 个候选标题和 10 页课程。真实练习提交后模拟丢失 HTTP 回复，刷新后核对了原始答案。

导出的草稿包重新导入后含 40 道自检题。前测、练习和后测各记录 10 题，第一题通过界面作答，其余通过真实 RPC 提交。所有自检均保留待验证状态，独立通过数为零。七天复测不能提前开启。停止并重启 Go 进程后，新的浏览器会话恢复了原答案、三阶段记录和阅读位置。

这次模型复测后又调整了手机编辑器高度、旧版包提示和同版本冲突处理。最终版另行跑过无模型 HTTP 与移动模拟回归。

## 边界

- [真实模型验收记录](UI_ACCEPTANCE_2026-10-31.md)记录了四份原创 SQL Markdown 材料从导入到生成、作答、自检包导出、再导入和重启恢复的一次实测。该记录里的部分截图属于早期界面。生成的答案始终待验证，模型调用还受供应商、输出格式和时限影响。
- 浏览器模拟无法代替手机输入法、真实设备手势或读屏语音。自动无障碍扫描仍有需复核的弹窗关联和对比度条目。
- 内置 SQL 包尚待人工教学审核。两套数据不能证明任意 SQL 等价。七天到期规则可自动测试，真实留存、教学效果和用户复用需要[独立试用](VALIDATION_PLAN.md)。
- 现阶段使用本地回环服务。不要将个人资料目录、模型凭据或学习记录上传到公共仓库。
