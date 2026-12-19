# 自动评测实现方案

STON-89 · v1 · 2026-12-19 · `agent/lead/ston-89` · [规格](spec.md)

## Summary

新增独立入口和顺序评测器。两种模式共用真实执行、记账、追踪和判卷流程，只切换 Provider 工厂。判卷依据本次工作区的实际内容。已完成的执行可以在判卷时失败，二者的状态分别保留。

## Technical Context

- 基线为 `90cfc62e7cea02b7e6313500274e6563190d142c`。Go 1.25，沿用现有模块、模型适配器和标准库，在 macOS/Linux 本地运行。
- 每次处理一题，内置两题。每题有独立时限、轮数、目录、会话、账本和追踪。输出保留可复算的 CNY 精度。评测管线测试离线运行。
- 保留 `cmd/claw` 和原有 8 次工具上限。沿用引擎的上下文预算、错误传播和追踪脱敏规则。

## Constitution Check

设计前检查了项目宪章，当前为未填写模板。按工单验收与仓库实际约束设计。设计后复核通过，沿用现有依赖，不改变日常命令或默认分支，不接触实际凭据。开发及两位 QA 各自使用独立工作树。

## Project Structure

### Documentation (this feature)

本目录保存 [取舍](research.md)、[数据与状态](data-model.md)、[命令契约](contracts/bench.md)、[复验方法](quickstart.md)、[检查记录](checklists/requirements.md) 和 [任务](tasks.md)。

### Source Code (repository root)

| 路径 | 职责 |
|---|---|
| `internal/eval/benchmark.go` | TestCase、TestResult、BenchmarkRunner、RunSuite、每题生命周期与汇总 |
| `internal/eval/cases.go` | 内置题目、可信初始文件及独立判卷，可将子进程处理放在同包 |
| `cmd/bench/main.go` | 真实与离线工厂、取消信号、报告及退出状态 |
| `internal/eval/benchmark_test.go`、`cmd/bench/main_test.go` | 真实引擎配脚本化 Provider、判卷反例、命令回归 |

## Phase 0 · 复用与边界

沿用第 18、19 讲，见 [设计依据](research.md)。只在题目定义和离线工厂内处理具体题目。新增可信 TestCase 时，通用运行器和真实 Provider 均无需识别题号或预置回答。

## Phase 1 · 生命周期与判分

1. **FR-001、002、005、006**　RunSuite 按序调用单题函数，进入即开始计时、设置本题 context 和统一收尾。用 os.MkdirTemp 创建私有目录，题号只作报告标识。Setup 用固定字节写入起点。整个流程含准备和判卷共用一个截止时间。单题失败继续，父级取消停止新工作。
2. **FR-002、003、005**　为每次尝试创建唯一 Session，WorkDir 为本题目录。工厂产生独立 Provider，外包一层 NewCostTracker。只向本题开放绑定该根的 read_file、edit_file、write_file，按题限制可写目标，禁止写入 .claw、判卷材料与可信实现。部分初始化失败也关闭已打开的工具。使用 NewAgentEngine，关闭规划和思考，设 MaxTurns 后调用 Handle，由其进入 Run。用请求次数、ErrTurnLimit 和追踪验证边界。
3. **FR-004**　引擎成功且未取消才执行可信 Validate。配置题解析完整 JSON，按结构与只改 version 的预期对象比较。拒绝歧义重复键、尾随内容和其余字段变化。乘法题由 Setup 写好固定 go.mod 和 math.go，核对未改动。在原目录显式指定源码和测试运行 `go test -json -count=1 math.go math_test.go`。在新临时副本使用相同测试，仅替换乘法为错误运算。原版至少一个具名测试通过且整体成功，副本须有相同测试的失败事件及非零退出。构建错误、空跑、超时、进程启动错误均不得算作检出。副本用完即清理。
4. **FR-002、004、005、006**　验证命令由评测器固定并以本题目录为 Dir，变异复测只在副本执行。用 CommandContext 或等效机制取消并回收子进程及其后代，限制输出摘要。只运行符合题目约束的测试源码，提示词明确仅使用 testing 和纯乘法断言。运行前检查语法树、导入和入口，拒绝额外初始化、编译指令及越权能力。子进程仅继承所需环境，禁用联网取模块和外部工作区，不传密钥。临时目录只隔离题目数据，不能当作通用代码沙箱。
5. **FR-001、006、007**　收尾读取 UsageSnapshot、Unpriced 和 MissingUsage，包含失败前已记账请求。以本次会话 IDTag 在私有目录关联本次唯一追踪，缺失时给出诊断并保留主错误。保留可复查的交卷和追踪，测试默认由临时目录回收，交接所需的失败证据单独保留脱敏副本。汇总取全部结果，先打印再确定退出状态。

## 验证与交接

依 [复验方法](quickstart.md) 执行，回传实际命令、两种离线成绩及失败断言与追踪。开发交出提交和 Tree 后，两位 QA 各核对同版，独测流程回归与边界异常，再交换证据交叉复验。换版重测。验证通过后由主管审核，原开发另行核对待推历史与验收 Tree。
