# PageDrill 开发指南

## 本地 Web

Go 模块为 `github.com/sadbody123/pagedrill`。安装 Go 1.26 与 Node.js 24 后，从仓库根目录运行以下命令。只想试用可直接看[构建与启动](DEPLOYMENT.md)。

```sh
npm ci
npm run api:generate
npm run frontend:typecheck
npm run frontend:test
npm run frontend:build
go test ./...
go vet ./...
npx playwright install chromium webkit
npm run frontend:e2e:http
npm run frontend:e2e:mobile
npm run frontend:e2e
```

Go 编译时嵌入 `frontend/dist`。界面修改后重新运行 `npm run frontend:build`，再执行 `go run ./cmd/server`。仅启动 Vite 无法提供 Go 接口。改动 RPC 方法或类型时，把 [OpenAPI](openapi.json) 和[生成客户端](../frontend/src/api/generated.ts)一起提交。

## 可选的桌面开发

调试兼容入口另需 Wails CLI 2.13.0 和平台 WebView 依赖。请分别执行开发或生产构建命令。

```sh
wails dev
wails build -clean
```

在受限环境中可把 Go 缓存和构建期数据目录放在仓库内：

```powershell
$env:GOCACHE="$PWD/.cache/go-build"
$env:GOMODCACHE="$PWD/.cache/go-mod"
$env:COURSE_GENERATOR_DATA_DIR="$PWD/.cache/wails-data"
$env:COURSE_GENERATOR_LEGACY_DIR="$PWD/.cache/wails-legacy"
wails build -clean
```

## 约定

- 纯业务规则放 `internal/domain`，事务编排放 `internal/appcore`，外部系统放 adapter 包。
- 数据库变更新增 Goose migration，不改已发布 migration。
- 新 Web 界面使用 [统一 HTTP／SSE 白名单与生成客户端](LOCAL_WEB.md)，Wails 兼容页保留已有绑定；评分、学习规则与持久化仍只在 Go 核心实现。
- 模型输出使用 Eino 强类型图和严格 JSON，不用正则修补；新增 checkpoint 类型必须通过 `schema.Register` 注册。
- 日志不得包含 API Key、完整资料正文或学生原始答案。

## 测试

`frontend:e2e:http` 启动真实 Go 服务、SQLite 与 SQL 评分进程。`frontend:e2e:mobile` 覆盖 Chromium 和 WebKit 触摸模拟。`frontend:e2e` 使用 Wails 测试绑定，只验证兼容界面。真实模型验收需要显式启用，会消耗模型额度，默认 CI 不运行，详见[复验命令与范围](LIVE_MODEL_ACCEPTANCE.md)。

Domain 覆盖 BKT、评分和跳页；adapter 覆盖 ZIP Slip、XML 实体、压缩炸弹、损坏 OOXML、超大文件、PDF、目录签名、OCR、fuzz 种子和模型错误；application 覆盖幂等、节点 checkpoint、任务恢复、迁移、动态练习和完整学生旅程；前端执行类型检查、Vitest、Playwright 桌面/窄屏与键盘流程；PPTX 检查关系、图片、可编辑文本、16:9，并在 CI 用 LibreOffice 渲染做非空像素验收。独立性能任务检查 3 秒冷启动与 10 万内容单元 300ms 暖查询。`npm audit --audit-level=high` 是 CI 门禁。
