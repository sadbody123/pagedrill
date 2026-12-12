# PageDrill 发布指南

公开源码可按[本地 Web 指南](DEPLOYMENT.md)构建运行。下文说明兼容桌面安装包的候选构建和发布条件。默认候选版本为 `v1.0.0-beta.1`，实际可下载文件以 [Releases](https://github.com/sadbody123/pagedrill/releases) 为准。

## 门禁

合并前后均应核验 `build/appicon.png`、`build/linux/nfpm.yaml` 和 `build/linux/pagedrill.desktop` 已进入 Git。`build/bin` 和本地生成的安装器不提交。可手动触发 [Release 工作流](../.github/workflows/release.yml)构建候选安装包，执行 CLI 冒烟测试并上传 SBOM、构建证明和 Actions 工件。只有推送版本标签触发的运行才会创建公开 Release。

1. 前端类型、Vitest、生产构建、真实 HTTP 学习流程与 Playwright 移动模拟通过。
2. `go test ./...` 与 `go vet ./...` 通过。
3. Windows、macOS、Linux 原生 Wails 构建通过。
4. 新安装、旧库迁移、备份恢复、任务重启和完整学习旅程通过。
5. PDF/OOXML/OCR、四阶段任务、动态练习、主动恢复页面和 LibreOffice PPTX 渲染验收通过。
6. 冷启动低于 3 秒、10 万内容单元暖查询低于 300ms、取消低于 2 秒、进度心跳不超过 500ms。
7. `npm audit --audit-level=high` 为零高危，并审查 AGPL、Go/Node 依赖和开放资料许可证。
8. 发布 Windows EXE/NSIS、macOS App ZIP/DMG、Linux DEB/AppImage、SHA-256、SPDX JSON SBOM、GitHub artifact attestation 和发行说明。

推送 `v*` tag 触发 `.github/workflows/release.yml`。tag 会通过 `ldflags` 写入 `doctor` 和设置页；带连字符的版本标为 prerelease。Go 测试之前必须先构建前端，以满足 Wails 内嵌资源要求。Windows runner 安装 NSIS 后将编译器目录加入后续步骤的 PATH；macOS 使用 `hdiutil` 生成 DMG；Linux 先从应用图标生成 512×512 PNG，再打包 DEB/AppImage。

## 构建证明

公开仓库使用 `actions/attest` 上传证明，并把签名 bundle 随安装包发布。个人私有仓库不支持 GitHub 的证明存储 API；此时使用官方 `@actions/attest` SDK 的 `skipWrite` 导出相同格式的私有 Sigstore 签名 bundle，不更改仓库可见性。依赖在独立的 `scripts/provenance` 目录锁定，仅在 CI 构建时安装，不进入桌面运行时；其中将签名器所需的 `@sigstore/core` 固定为修复 DSSE 类型绑定问题的 `3.2.1`，并执行 npm 审计。参考 [Action 支持范围](https://github.com/actions/attest#readme)、[官方签名 SDK](https://github.com/actions/toolkit/tree/main/packages/attest) 和 [安全公告](https://github.com/advisories/GHSA-jfc7-64v2-mr8c)。

每个平台的安装包与 SPDX SBOM 的证明位于 `pagedrill-<platform>.sigstore.json`。CI 用 GitHub CLI 逐一验证 SHA-256、签名、源码提交、git ref、工作流身份和托管 runner。以下命令在下载目录执行，将 `ARTIFACT` 和 `PLATFORM` 替换为实际文件名和平台标识。

```bash
sha256sum -c SHA256SUMS
gh attestation verify ARTIFACT --repo sadbody123/pagedrill \
  --bundle pagedrill-PLATFORM.sigstore.json \
  --signer-workflow sadbody123/pagedrill/.github/workflows/release.yml \
  --deny-self-hosted-runners
```

核验指定版本时还应提供 `--source-ref refs/tags/<version>` 和该版本的 `--source-digest <commit>`。bundle 文件本身不是它自己的证明对象。
