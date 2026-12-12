# PageDrill 文档

## 在本机试做第一题

安装 Go 1.26 和 Node.js 24，在终端运行以下命令。

```sh
git clone https://github.com/sadbody123/pagedrill.git
cd pagedrill
npm ci
npm run frontend:build
go run ./cmd/server
```

打开终端显示的本机地址，通常是 [127.0.0.1:17373](http://127.0.0.1:17373)。在“学习项目”选择“SQL 查询与常见误区”，进入前测即可作答。内置练习与评分无需注册或配置模型。按 Ctrl+C 停止服务。

- [学习包使用与编辑](LEARNING_PACKS.md)介绍四阶段任务、评分方式、内容版本和导出。
- [本地 Web 与数据边界](LOCAL_WEB.md)说明浏览器如何与同一台电脑上的 Go 服务通信。
- [构建与启动](DEPLOYMENT.md)介绍可独立运行的 Web 程序和兼容桌面入口。

## 使用与运维

- [可选模型、OCR 和资料隐私](CONFIGURATION.md)
- [备份与恢复](OPERATIONS.md)
- [故障排查](TROUBLESHOOTING.md)与[日志](LOGGING.md)

## 开发与发布

- [贡献与 PR 审核](../CONTRIBUTING.md)、[开发指南](DEVELOPMENT.md)和[架构](ARCHITECTURE.md)
- [HTTP、CLI 和桌面接口](API.md)与[OpenAPI 契约](openapi.json)
- [工程验收](LEARNING_PROJECT_ACCEPTANCE.md)、[真实模型与浏览器模拟](LIVE_MODEL_ACCEPTANCE.md)和[旧桌面迁移记录](ACCEPTANCE.md)
- [产品验证计划](VALIDATION_PLAN.md)与[研究路线](RESEARCH_AND_ROADMAP.md)
- [发布指南](RELEASE.md)、[许可说明](LICENSING.md)和[安全政策](../SECURITY.md)

## 稳定性约定

桌面绑定和数据库 schema 在 `v1.0.0` 前仍可能调整。迁移必须先备份、后校验，失败时不得修改旧数据库。课程生成只使用可定位证据，覆盖不足时应停止并给出恢复操作。
