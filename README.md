# PageDrill

**把技术资料变成能动手练、能带走的学习项目。**

[English](README.en.md) · [学习包指南](docs/LEARNING_PACKS.md) · [贡献指南](CONTRIBUTING.md) · [技术预览验收](docs/PREVIEW.md)

先试一道题。怎样找出分数至少为 70 的人，并保留重名的两条记录？在 PageDrill 里写下查询，SQLite 会用两套数据检查结果。完成前测和练习后，再用新任务做后测，七天后回来复测。

![PageDrill 中的 SQL 学习项目和四个学习阶段](docs/images/ui-real-projects.png)

## 立即体验

构建需要 **Go 1.26+、Node.js 24**；运行构建产物只需一个 Go 程序和浏览器，不需要 Python、Node 服务或 Wails。

```sh
git clone https://github.com/sadbody123/pagedrill.git
cd pagedrill
npm ci
npm run web:build
```

Windows 启动 `build/bin/server.exe`；macOS/Linux 启动 `./build/bin/server`。打开终端打印的 `http://127.0.0.1:17373`。也可运行 `npm run web:serve`。首次进入 SQL 项目不需要注册、API Key 或上传个人文件。

1. 依次选择「开始学习」和「开始前测」。
2. 写 SQL 并提交；结果在独立 SQLite 工作进程中执行。
3. 在练习阶段阅读短讲解并试运行查询。正式提交单独记录。
4. 完成六技能独立后测，七天后回来复测。
5. 导出 ZIP，让别人导入、修改和重新运行；个人回答另存。

<details>
<summary>查看真实 HTTP 后端的 SQL 练习界面</summary>

![实际运行的 SQL 学习项目](docs/images/ui-real-first-task.png)

[手机首页](docs/images/ui-real-projects-mobile.png) · [手机作答](docs/images/ui-real-mobile-answer.png) · [查看作答记录](docs/images/ui-real-learning-records.png)

浅色学习工作台、手机作答、草稿恢复与统一学习记录的实现和验收见 [UI 验收记录](docs/UI_ACCEPTANCE_2026-10-30.md)。

真实模型完整旅程、进程重启、Chromium／WebKit 移动模拟及原生 200% 缩放见 [补充验收](docs/UI_ACCEPTANCE_2026-10-31.md)。
</details>

## 当前能做什么

| 工作流 | 实现与边界 |
|---|---|
| 无模型学习 | SQL 过滤、NULL、JOIN、聚合、HAVING、排序；30 题、每题两套数据 |
| 可解释补缺 | 人工审核包可按独立前测及先修关系跳过练习；内置包仍待人工教学审核，默认完整路线 |
| 独立检验 | 前测、练习、后测、七天复测分开；提示、正式提交、阅读分别记录，不展示虚构掌握度百分比 |
| 用户拥有内容 | JSON/Markdown/ZIP；来源定位与许可、内容哈希、可编辑数据与评分规则；个人记录不混入分享包 |
| 使用个人资料 | PDF/PPTX/DOCX/Markdown/TXT → 检索与来源 → 模型生成课程 → 待验证自检包；模型需要另行配置 |
| 稳定恢复 | 本地 SQLite、版本隔离、幂等答题、现有长任务取消/重试/checkpoint；重启后继续 |
| 兼容旧成果 | 历史课程、成绩、PPTX 与 Wails 保留；旧成绩标为旧规则，不转成新学习包验证结果 |

资料生成采用 Go + Eino + SQLite/FTS5；界面为 React + TypeScript + Vite。业务评分与学习状态只由 Go 维护，HTTP 客户端从统一 OpenAPI 契约生成。PPTX 是附加导出，当前新功能以本地 Web 为主。

## 修改并分享一个学习包

[`examples/sql-foundations`](examples/sql-foundations) 提供可修改的 Markdown、题目和数据。把 `server` 替换为构建产物路径：

```sh
server pack validate examples/sql-foundations
server pack check examples/sql-foundations
# 修改 lessons/*.md 与 manifest 中的版本和题目后：
server pack rehash examples/sql-foundations
server pack import examples/sql-foundations
server pack export CONTENT_HASH sql.zip
```

结构校验和参考查询自测不等于人工审核。详见[审核流程、格式与评分边界](docs/LEARNING_PACKS.md)。外部内容的修改、翻译和错误评分案例同样欢迎贡献，无需先理解全部 Agent 实现。

## 隐私与当前限制

- 默认只监听回环地址，校验会话、Host 与 Origin；首版不是远程托管、多用户或机构 LMS。
- 学习和评分可离线运行。个人资料使用云模型前须明确授权；密钥留在系统凭据库。
- 学习包包含可查看的参考答案，适合自主学习，不是防作弊考试。有限测试数据不能证明 SQL 对所有数据库都正确。
- 任意资料生成内容标为待验证；简答的字符串匹配不更新掌握度。旧 BKT 保留为历史实验，不作为新验证结论。
- 已用四份原创 SQL 文档跑通过一次真实模型流程。更多格式、人工逐题审核、真实用户访谈、跨设备试用及七天留存仍待验证。

下一阶段按[用户验证计划](docs/VALIDATION_PLAN.md)执行：先观察 8–12 人的实际问题，再做 20–30 人试用；达到独立完成、复用和内容贡献门槛后再扩大传播。

## 开发、测试与贡献

```sh
npm run api:generate
npm run frontend:typecheck
npm run frontend:test
npm run frontend:build
go test ./...
go vet ./...
npm run frontend:e2e:http
npm run frontend:e2e:mobile
```

首次运行浏览器测试前执行 `npx playwright install chromium webkit`。HTTP 端到端测试使用真实 Go 服务和 SQL 子进程；旧 Wails 模拟绑定测试单独保留。构建和运行方式见 [LOCAL_WEB.md](docs/LOCAL_WEB.md)。外部修改请通过 fork 和 PR 提交，由 [@sadbody123](https://github.com/sadbody123) 审核。欢迎从[贡献说明](CONTRIBUTING.md)、解释修订、翻译或评分边界案例开始。

代码：**AGPL-3.0-only**，见 [LICENSE](LICENSE)。原创 SQL 示例内容与合成数据：**CC BY 4.0**，见 [examples/LICENSE](examples/LICENSE)。其他来源保留原许可与署名。
