# 开放学习包 v1

PageDrill 学习包包含可编辑的内容与评分资料。个人回答、阅读状态和审核决定留在本机数据库，普通应用的模型密钥保存在系统凭据库。导出的参考答案可以查看，学习包适合自学，不适合防作弊考试。

## 第一个学习项目

按[本地 Web 快速体验](DEPLOYMENT.md)构建并启动程序，打开终端显示的回环地址。也可在构建前端后运行 `go run ./cmd/server`。

进入 SQL 项目，依次完成前测、练习、独立后测；后测完成满七天后显示复测。应用关闭时不运行常驻调度。刷新、退出和重新启动保留阶段进度。题目提交不可覆盖；重复提交返回原结果。练习阶段可先多次试运行，最后正式提交；试运行反馈记为辅助，不把随后通过算作无辅助首次作答。不会的题可以提交“尚不会”，会记录为未通过。

六项技能：过滤、NULL、JOIN、聚合、HAVING、排序。前测每技能两题；其他三个阶段每技能一题。30 题分别绑定两套数据。预制包学习、试运行与评分不调用模型。

内置包默认**待人工审核**。自动验证所有参考查询不能证明题意、教学内容或学习效果正确。只有本机人工审核记录存在时，两道前测均独立通过且先修也满足的技能才可以跳过练习；未审核包走完整路线。阅读完成、试运行、提示后通过与独立通过分开处理。

## 使用同一核心的 CLI

也可以直接在终端学习。以下命令里的 `server` 代表本地程序路径，Windows 用 `.\build\bin\server.exe`，macOS 和 Linux 用 `./build/bin/server`。将 `CONTENT_HASH` 换成导入返回的内容哈希，`ASSESSMENT_ID` 换成前测 ID。示例的 `learn answer` 会正式提交第一题。

```sh
server pack import examples/sql-foundations
server learn package CONTENT_HASH
server learn start CONTENT_HASH pretest
server learn answer ASSESSMENT_ID filter_1 "SELECT name FROM people WHERE score >= 70"
server learn show ASSESSMENT_ID
server learn progress CONTENT_HASH
server learn due
```

`learn start` 同样接受 `practice`、`posttest`、`review_7d`，遵守相同阶段与七天门槛。`learn hint`、`learn try`、`learn read` 对应提示、练习试运行和阅读完成；CLI 不测量思考时间，回答时长记为 0（未知）。所有入口共享个人记录和幂等规则。

## 文件与编辑

```text
manifest.json           # 版本、来源、技能、题目、评分数据、SHA-256
lessons/filter.md        # Markdown 学习单元；内容也同步在 manifest 中
lessons/…
README.md
```

仓库里的 `examples/sql-foundations/` 是可提交修改的样例。SQL 题使用声明式数据表、列、行和参考 SELECT 查询；包里不能注册脚本、插件或自定义可执行评分器。`kind: self_check` 是无法可靠自动判断的自检草稿，始终保存为 `unverified`。

编辑流程（将 `server` 换成你的可执行文件路径）：

```sh
server pack example sql.zip
# 解压 ZIP；修改 lessons/*.md 或题目；在 manifest.json 中提升 version
server pack rehash ./sql
server pack validate ./sql
server pack check ./sql
server pack import ./sql
server pack export CONTENT_HASH revised-sql.zip
```

`rehash DIRECTORY` 将 Markdown 同步入 manifest；`rehash manifest.json` 只更新 JSON 的哈希。ZIP/目录中的 Markdown 与 manifest 不一致时拒绝导入，避免修改被静默忽略。`validate` 检查结构、哈希和引用；`check` 用工作进程执行参考查询，两者均不授予人工审核资格。修改内容必须提升版本；同一 ID/version 对应不同内容会被拒绝。已有学习记录不会被覆盖或转移到新哈希。评分器版本变化后，旧评分也标为待复查并退出自动跳过的依据；需要重新验证时发行新包版本，不重写历史正式答案。较早导入版本显示“待复查”；这里的当前版本指最后导入的不同版本，不做语义版本大小推断。

## 人工审核与贡献

逐题核对题面、指定列、排序、重复行、NULL、空结果、边界值、参考答案与来源。主动写至少一个常见错误答案，确认测试数据能区分；检查先修关系和阶段间独立性。记录审核者、日期、包哈希与发现的问题。修复后重新跑 `pack check`，再由实际审核者执行：

```sh
server pack review CONTENT_HASH REVIEWER_NAME
```

命令再次检查参考查询并在本机记录审核者与时间。这是审核者的声明，不是项目方对其内容的认证。导出不会携带该信任决定；接收者重新审核。不要替未实际审核的内容执行此命令。

适合首次贡献的工作：改进一段解释、补充常见错误 SQL、增加区分错误的评分数据、翻译一个学习单元、修复来源定位。请附上旧题面、问题、修改和验证结果。首次贡献不需要了解 Eino 工作流。

## 来源、许可与隐私

来源包含 URL/URN、标题、定位、许可和修订标识。v1 不自动抓取网页来检测上游变化；维护者更新来源修订和包版本后，旧结果保留并提示待复查。不要将链接存在视为事实已核验。

项目原创 SQL 文字、题目和合成数据采用 CC BY 4.0；代码仍为 AGPL-3.0-only。原始来源保留自己的许可，链接不代表再分发许可。个人资料生成的课程可导出为自检学习草稿，默认 `private-no-redistribution`，保留文档 URN、内容摘要哈希和可移植定位；不携带原件、机器文件路径、密钥或个人答案。其他机器无法凭 URN 获取原件，须由有权限的人另行提供。

学习包 ZIP 与“导出个人记录”是两个不同操作。个人记录包含原始答案和时间，分享前自行检查。用户主动写在题面、讲解、回答中的私人信息不会被语义脱敏。

## 评分边界

参考查询与答题查询分别在全新内存库中运行。比较列数、数据类型、每一行、重复次数、NULL；排序题还比较行序，列别名不参与比较。多套有限数据降低硬编码和偶合风险，但不能证明两个 SQL 对所有数据库等价；浮点结果采用精确 JSON 数值比较，v1 不支持自定义容差。

仅支持 SQLite 的只读查询子集，无注释、多语句、挂载库、PRAGMA、扩展加载、递归 CTE或任意函数。允许 count/sum/avg/min/max/coalesce/ifnull/nullif/abs/round/length/lower/upper。合法 SQL 也可能超出该子集，界面会说明拒绝原因。

同一二进制通过 `sql-worker` 启动短命进程；只传题目合成数据和回答，不传应用库路径、用户环境或凭据。authorizer 默认拒绝，允许对明确的练习表只读访问。SQLite 堆 64 MiB；Go 软内存目标 128 MiB；查询上下文 3 秒、父进程总时限 5 秒；最多两名工作进程；输出最多 2,000 行/256 KiB，并限制 SQL 长度、列数、表达式深度、附加库和虚拟机指令。软内存目标不是操作系统硬隔离。评分资源耗尽、超时、进程故障不会存入已验证结果。该运行器不是通用不可信代码沙箱。
