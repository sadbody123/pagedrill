# 构建与启动 PageDrill

## 推荐入口 · 本地 Web

在装有 Go 1.26 和 Node.js 24 的电脑上，从[源码仓库](https://github.com/sadbody123/pagedrill)根目录运行以下命令。

```sh
npm ci
npm run web:build
```

| 环境 | 在仓库根目录启动 |
| --- | --- |
| Windows PowerShell | `.\build\bin\server.exe` |
| macOS 或 Linux | `./build/bin/server` |

打开终端输出的地址，默认是 [http://127.0.0.1:17373](http://127.0.0.1:17373)。进入“学习项目”里的 SQL 项目即可完成前测、练习和后测，详见[学习包说明](LEARNING_PACKS.md)。仅当使用自己的资料生成课程时才需要[配置模型](CONFIGURATION.md)。

这个 Go 程序已嵌入编译后的前端，运行时不依赖 Node、Python 或外部数据库。按 Ctrl+C 停止服务。如需换端口，在启动命令后加 `serve --addr 127.0.0.1:17380`。保留回环地址，不要通过反向代理或端口转发向公网开放。完整数据和兼容目录说明见[本地 Web](LOCAL_WEB.md)。

## 可选入口 · Wails 兼容桌面

桌面程序 `pagedrill`（Windows 为 `pagedrill.exe`）保留原有课程生成、浏览、备份和 CLI。完整学习包界面使用上面的本地 Web 入口。桌面构建另需 Wails CLI 和系统 WebView。

```sh
go install github.com/wailsapp/wails/v2/cmd/wails@v2.13.0
wails build -clean -trimpath
```

Ubuntu 24.04 安装 `libgtk-3-dev`、`libwebkit2gtk-4.1-dev` 并使用 `wails build -clean -tags webkit2_41`。Windows 需要 WebView2，macOS 使用系统 WebKit。

Windows 安装器构建需要 NSIS：`wails build -clean -trimpath -nsis -installscope user`。受限构建环境可设置 `COURSE_GENERATOR_DATA_DIR` 与 `COURSE_GENERATOR_LEGACY_DIR` 到工作区临时目录，避免绑定生成阶段访问用户配置目录。

桌面打包和校验流程见[发布指南](RELEASE.md)。请以 [Releases](https://github.com/sadbody123/pagedrill/releases) 中已经发布的文件为准。
