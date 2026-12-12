# 参与 PageDrill

第一次参与可以从[内置 SQL 学习包](examples/sql-foundations/)开始。改进一道题的表述、补充容易误判的查询、翻译讲解或修正来源，都能帮助下一位学习者。用[本地 Web 快速体验](docs/DEPLOYMENT.md)就能查看实际效果，无需配置模型。

## 提交与审核

1. Fork [sadbody123/pagedrill](https://github.com/sadbody123/pagedrill)，从最新的 `main` 建立分支，只向自己的 fork 推送。
2. 向上游 `main` 发起 Pull Request。请写清问题、复现步骤、改动、验证结果和数据迁移影响。界面改动请附桌面与窄屏截图，遮盖私人资料。
3. 外部 PR 仅由仓库所有者 [@sadbody123](https://github.com/sadbody123) 审核批准后合并。请勿直推上游，其他人的评审意见和 CI 成功均不能代替所有者批准。更新提交后请等待再次审阅。GitHub 不允许作者批准自己的 PR，这也适用于所有者本人。

安全问题请走[私密报告](SECURITY.md)。请勿在 Issue、PR、截图或代码中提交凭据、个人答案、资料原文、未经授权的素材、本地数据库或生成的安装包。

## 修改学习内容

在 `examples/sql-foundations/` 修改 Markdown 或题目后，提升 `manifest.json` 的 `version`，在仓库根目录依次运行以下命令。首次运行前请先按[构建说明](docs/DEPLOYMENT.md)生成前端资源。

```sh
go run ./cmd/server pack rehash examples/sql-foundations
go run ./cmd/server pack validate examples/sql-foundations
go run ./cmd/server pack check examples/sql-foundations
```

要试做新版本，可在[独立数据目录](docs/CONFIGURATION.md)中运行 `go run ./cmd/server pack import examples/sql-foundations`，随后使用相同目录启动 Web。内置版本由 [Flagship](internal/learningpack/flagship.go) 提供，编辑样例目录不会自动更改内置内容。若要同步替换内置版本，请在 PR 中说明。

评分修正请附至少一条原来会误判的答案和预期结果。自动校验只能证明结构和参考查询通过。人工审核需由实际核对过内容的人记录，详见[学习包审核与许可](docs/LEARNING_PACKS.md)。试用观察请遵循[匿名记录与验证计划](docs/VALIDATION_PLAN.md)。

## 修改代码

需要 Go 1.26 和 Node.js 24。Web 开发无需安装 Wails。以下命令从仓库根目录执行。

```sh
npm ci
npm run api:generate
npm run frontend:typecheck
npm run frontend:test
npm run frontend:build
go test ./...
go vet ./...
npx playwright install chromium
npm run frontend:e2e:http
```

- 学习规则、评分与持久化由 Go 核心负责。Web 接口先加入 Go 方法白名单，用 `npm run api:generate` 同步 OpenAPI 和 TypeScript 客户端。
- 数据库变更新增 Goose 迁移及迁移、回滚测试。模型节点需覆盖超时、取消、结构化输出校验与模型失败。
- 学习流程改动应通过真实 Go HTTP 验收。Wails 兼容测试使用模拟绑定，移动模拟和真实模型的单独操作见[开发指南](docs/DEVELOPMENT.md)。
- 用户可见改动请同步更新 README、对应文档和 CHANGELOG。

提交代码即表示贡献按 `AGPL-3.0-only` 发布。原创示例内容按[示例许可](examples/LICENSE)发布，保留来源的原有许可与署名。
