# Implementation Plan · 第 06 步极简工具集

STON-8 · 06-v1 · 2026-12-16 · `codex/STON-8` · [规格](spec.md) · [任务](tasks.md)

## Summary · 实施思路

沿用第 05 步的 `BaseTool`、`Registry`、`read_file` 和引擎。仅给主动开启的离线演示装配一个顺序脚本、一个本次专用注册表和三个工具。默认仍读样例，带参数仍回显，配置远端时只登记模拟天气。不开通通用 Shell。完整设计获批后才实施。

## Technical Context · 技术环境

- 基线 `main@8ff9be625b82b90a41ee39f6a855b474207519fd`，模块 `github.com/stone/tiny-claw-go`，Go 1.25，登记环境 Darwin、Go 1.25.14、系统 Bash 3.2。标准库即可，无新增模块或服务。
- 本机 CLI，独占稳定临时目录，合成短文本，顺序执行。无持久化配置、数据库或迁移。验证用独立文件读取、计数替身、真实受控命令、短命测试子进程和两种本地模拟协议。无外网和真实凭证。
- 每次演示四轮行动、零额外规划、三次工具调用、最多一份待核对结果。命令执行最多 30 秒，父期限优先。预览正文共用 8000 字节。仅核实可控前台进程。
- 同版评审包中的 `research.md`、`data-model.md`、`contracts/api.md`、`design/`、`checklists/`、`quickstart.md`、`trace.json` 提供依据、完整接口、数据约束和验收映射。下面保留实施与回归所需的核心约定。

## Constitution Check · 前后检查

基线的 `.specify/memory/constitution.md` 为未实例化模板，未定义生效的项目原则。采用项目 Spec Kit 1.5.0、已选 06-v1 和此前的读取与分发契约。设计前核实真实模块、原入口和工具所有权。设计后核对九条路径、无共享接口变更、无新增依赖、无远端权限和全部十一项必验范围。无须修改宪章。设计审阅和实施验收分别由负责人决定。

## Project Structure · 仅以下九项进入候选版本

| 文件 | 用途 |
| --- | --- |
| `internal/tools/write_file.go`、`internal/tools/write_file_test.go` | 参数共用校验、写根、文件与链接检查、拒绝状态 |
| `internal/tools/bash.go`、`internal/tools/bash_test.go` | 受限命令与可注入执行器、输出和取消 |
| `cmd/claw/main.go`、`cmd/claw/main_test.go` | 选择入口、逐轮验证、清理与协议回归 |
| `specs/005-minimal-tools/spec.md`、`specs/005-minimal-tools/plan.md`、`specs/005-minimal-tools/tasks.md` | 本版冻结后由 Go 岗集成原文 |

不改 `internal/engine`、`schema`、`provider`、旧工具、既有规格、模块依赖或持久配置。三份规格以外的材料随工单交付。

## Phase 0 · 决策依据

`registry.go` 出错后只留通用消息。`loop.go` 可在同轮逐项执行，观察不带成功位，非空回答会立即打印。选择保留路径回执、在进入对话前检查输出、逐条对照实际结果和清理后展示。单看观察无法区分失败冒充成功，单看成功位会漏掉版本被换。代价是一份短结果与本地校验，不引入通用任务框架。

## Phase 1 · 接口和关键顺序

1. **API-01 / API-02**　两工具定义按名独立。严格读取单对象和原始转义，拒绝未知、重复、缺失、错型、null、无效 UTF-8 和未配对代理项。`NewWriteFileTool(workDir string) (*WriteFileTool, error)` 持有独立 `os.Root`。精确小写 `path`、`content` 必填，空正文合法。对未清理原文复用 `validPath` 并拒绝 NUL、反斜线、空段、点段。逐级 `Root.Lstat`，父必须是真目录，已有目标须普通且可证明 `Nlink == 1`。符号链接全拒。只对确实不存在的段停止预检。检查取消，按需 `Root.MkdirAll` 申请 0700，`Root.WriteFile` 申请 0600，成功只返回相对路径。失败不返片段。校验零写入，真实 I/O 故障可能留残余。
2. **API-03**　`NewBashTool(workDir string) (*BashTool, error)` 内部委托 `NewBashToolWithRunner(workDir, RunLocalBash)`。`BashRunner` 签名为 `func(context.Context, string, string, io.Writer) error`，参数依次为上下文、目录、命令和合并输出。只收小写 `command`，只准 `pwd`、`go version`。空执行器、无效目录、变形命令和预取消零启动。新演示另注入仅接受 `go version` 的函数。替身走同一入口。真实执行器用 `exec.CommandContext(ctx, "bash", "-c", command)` 和 `cmd.Dir`，校验 Bash 和 Go 安装来源。使用受信 PATH、临时 HOME/TMPDIR、固定语言环境和禁用工具链下载、代理、校验库及用户配置的最小环境。不得继承凭证或启动脚本。同步回收，`WaitDelay` 取 250 毫秒处理异常收尾。
3. **API-04 / API-05**　同一 writer 指针边收边限量，第 8001 字节置截断位并继续消费。只检查起点在前 8000 字节的字符，跨界有效字符舍去，起点在范围内的非法或自然残缺字符拒绝。合法前缀之后独立的非法字节不影响前缀。超限成功另附 `\n[已截断]`。失败返回空正文与固定分类错误，本机能看到实际截断提示，优先识别上下文错误。注册表保留原 ID、`IsError=true` 和 `tool execution failed`，未登记为 `unknown tool`。工具外层在 Registry 接收结果前保留固定诊断，禁止重跑。在 CLI 装配处给引擎的工作目录日志字段传固定代称，真实目录只供工具使用。
4. **API-06 / API-07**　先解析配置。仅协议空且零参数且开关精确为 `1` 时进入演示。每次新建目录，读写分别开根。按名查找三工具，写 `demo/status.txt` 与 `status-` 后接 16 个随机字节的十六进制，再读同一路径，最后查版本。前三轮整批先验，每次只能有当前步骤一个准确 ID、名称和参数，禁止提前正文。按调用前历史长度锁定新行动和唯一观察，原请求独立拷贝。分发外层保留一份实际结果和工具名，未核对不再执行。逐字比对原请求、实际 ID、成功位及观察。路径或内容不符立即失败。版本须正常退出、无截断、至多 128 字节且整体匹配 `\Ago version go[0-9]+\.[0-9]+(\.[0-9]+)? [a-z0-9]+/[a-z0-9]+\n\z`。错值在返回注册表前拒绝。
5. 第四轮无工具，按三条观察暂存结果，清理后只向引擎返回空正文。清理函数只执行一次，覆盖全部错误出口。先回收进程，逆序关根，再只删自建目录。任何一步失败仍尝试余下清理。外层复核取消、运行与清理结果，成功才一次展示实际三项。终端写失败也非零退出，不重试。

## Phase 2 · 验证、停止与回退

批准后依次验写入、命令、组合和旧入口。执行 `go test ./internal/tools -v`、`go test ./...`、`go test -race ./internal/tools ./cmd/claw`、离线默认 `go run ./cmd/claw` 和 `LLM_PROTOCOL= CLAW_LOCAL_DEMO=1 go run ./cmd/claw`。对照同一受信 Go 的独立结果。保存实际读回值、版本、调用次数、退出码、故障前后状态与两种注入位置。两位 QA 分别在同一候选树、配置和环境验证全部 AC-01 至 AC-08 及 SC-01 至 SC-03，再双向交叉复验。

误写、误执行、泄漏、虚报或证据不全即停。撤掉单次开关恢复旧入口。需要时由获授权人员整体撤回九项差异，回归读取、回显、天气和调用上限。已截短的内容无法借代码回退恢复。无自动推送、合并或发布。
