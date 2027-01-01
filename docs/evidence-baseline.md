# 开发线基线证据（2026-12-31）

变更 ID：`dashu-knowledge-dev`。本文件只记录开发线命令输出与阻塞项，不作联签、契约冻结、真实联验或生产放行证据；「移交 ≠ 解除 ≠ 启用」。证据等级采用「模拟／真实组件集成／隔离端到端／正式验收」四级，缺项或失败不得勾选任务。

## 环境口径

- 本机存在两套 Go 工具链：`/opt/homebrew/bin/go` 为 `go1.27.5 darwin/arm64`（本文件基线登记口径）；`/usr/local/go/bin/go` 为 `go1.23.1 darwin/amd64`，在 `GOTOOLCHAIN=auto` 且 `go.mod` 要求 `go 1.24.0` 时自动切到 `go1.24.0 darwin/amd64` 工具链。
- 归档前复核（2026-12-31 02:08）在 `go1.24.0 darwin/amd64` 下复跑 `go test ./... -count=1`、`go vet ./...`、`go test -race ./... -count=1` 全部通过，`--- SKIP` 仍为 6 条；该结果只覆盖 amd64 工具链，不冒充 arm64 原生的 `go1.24.0` 同条件复测，也不提级证据等级。
- 命令工作目录：`dashu-knowledge`；`openspec validate` 在 OpenSpec 根执行。
- 归档版基线快照（12/29 首轮交付）：61 个 Go 文件／7676 行／24 个测试文件／363 个函数；脚本统计中文有效注释 421/421、最长函数 71 行。本轮收口后实现规模：77 个 Go 文件／11182 行／36 个测试文件／约 494 个 `func` 声明；两者口径不同，不作相互印证。

## 四项基线命令

| 命令 | 结果 | 输出摘要 |
|---|---|---|
| `go test ./... -count=1` | 通过 | 15 个包，其中 3 个 `[no test files]`；`cmd/knowledge`、`internal/application/context`、`internal/application/knowledge`、`internal/context-access`、`internal/domain/*`、`internal/infrastructure/*`、`internal/integration`、`internal/knowledge-access`、`internal/platform` 全部 `ok` |
| `go vet ./...` | 通过 | 无输出，退出码 0 |
| `go test -race ./... -count=1` | 通过 | 同上 15 个包，`ok` 覆盖并发路径 |
| `openspec validate dashu-knowledge-dev --strict` | 通过 | `Change 'dashu-knowledge-dev' is valid` |

附带静态门禁：`python3 scripts/check_go_quality.py` 通过，`violations: 0`、`chinese_comment_ratio: 1.000`、`max_columns: 120`、`max_function_lines: 80`。

## 跳过用例（不计为通过）

`go test -v ./... -count=1` 采集到 6 条 `--- SKIP`，全部因缺 `KNOWLEDGE_TEST_POSTGRES_DSN`：

- `TestWithinCommitsAndRollsBack`、`TestOperationByKeyAndConfirm`（`internal/infrastructure/contextstore`）
- `TestCleanupExplainUsesLeadingIndexes`、`TestSQLConstraintsRejectInvalidVersions`、`TestSQLConstraintsRejectInvalidCommands`（同上）
- `TestIsolatedIntegration`（`internal/integration`）

## 阻塞项（单列，不视为通过）

- `KNOWLEDGE_TEST_POSTGRES_DSN` 未设置：三表事务、约束反例、代表性 `EXPLAIN` 与隔离联调入口的 6 条用例跳过；按「真实组件集成（隔离 PostgreSQL 空库）」等级登记为缺失夹具，不以单测或静态核对冒充同条件复测。复测命令：
  ```
  cd dashu-knowledge && KNOWLEDGE_TEST_POSTGRES_DSN='host=... dbname=...' go test ./... -count=1
  ```
- `go1.24.0` arm64 原生同条件复测未取得：本机 arm64 侧仅 `go1.27.5`；`go1.24.0 darwin/amd64` 下三项命令已复核通过（见「环境口径」），架构不同不构成同条件复测，仍单列为阻塞，不手写替代校验结论。
- 独立恢复对账权威、逐操作受众/动作实际值、可信绑定事实、批准与源修订、精确正文复现、成果交接与收费模型计价上界均属 `KN-G1`–`KN-G5` 门禁首份交付物，见 `docs/gate-pending.md`；开发线只按 `default: DENY` 与候选坐标处理。
- `dashu-document` 仓基线已有与本变更无关的多项未提交改动（`M`／`D`），`openspec` 仓有其他变更在途；见 `docs/conflict-register.md` C-09，不触碰、不归因、不作为证据。
- 隔离证据边界：`internal/integration/entry_test.go` 使用测试专用 `testAuthority` 与 `blockedKnowledge`，明确登记知识检索联调阻塞，不伪造引用或空成功；`docs/fixture-blockers.md` 逐项记录证据等级。

## 第 5 组测试报告（上下文解析与九项维护）

证据等级：模拟（表驱动反例、`httptest` TLS 候选坐标桩、真实权威适配器接线核对）。不构成真实组件集成、隔离端到端或正式验收证据，不提级 `GATE_PENDING`。命令工作目录 `dashu-knowledge`。

### 表驱动 `t.Run` 与调用计数／0 业务写入断言

| 场景 | 用例与子用例数 | 断言的调用计数 | 0 业务写入 |
|---|---|---|---|
| 逐类限权、绑定与策略期限 | `internal/application/context.TestResolveAuthorityChain`（7）、`TestResolvePolicyAndIsolation`（5） | 逐类验权动作序列、词库/记忆读取次数、知识端口调用、策略读取次数；未选类别对应计数恒为 0 | `st.writes == 0` |
| `production` 解析权威链接通 | `internal/integration.TestProductionResolveAuthorityChain`（4） | 真实适配器 `authority:verify` 动作序列、逐类存储读取、知识端口调用 | `st.writes == 0` |
| 同进程桥接在线复核 | `TestKnowledgeBridge`（4）、`TestKnowledgeBridgeRevalidatesEveryInjection`（6） | `citationFake.calls == 步数`（无缓存、无重复检索）、接收主体序列；`TestKnowledgeBridgeHasNoLoopback` 静态断言零 HTTP 回环 | 只读解析，不触发写命令 |
| 批准绑定与源事件独立分支 | `TestApprovalBinding`、`TestReplayKeepsOriginalKey`（5）、`TestSourceEventBranch`（4）、`TestProductionMaintenanceAuthority`（7） | 批准消费次数、源修订核验次数、条件写次数 | 绑定不匹配、自报事件、错修订与乱序重放不新增版本 |
| 强条件写与隐藏读 | `TestStrongTag`（7）、`TestIdempotencyKey`（4）、`TestPatchGlossary`（6）、`TestHiddenReadsDoNotLeakHistory`（3） | 版本切换写入次数、详情/列表读取结果 | 撤权或失效后详情按 `404001` 隐藏且回执无历史正文 |
| 并发竞态 | `TestConcurrentMaintenanceOutcomes`（4，`go test -race ./internal/application/context/... -run TestConcurrentMaintenanceOutcomes -count=5` 通过） | 见下表 | 见下表 |

### 并发竞态调用计数（并发度 8）

| 场景 | 结果 | `writes` | `approvals` | `revisions` | `verifies` |
|---|---|---|---|---|---|
| 同键版本切换竞态 | 8 个原回执 | 1 | 0 | 0 | ≥8 |
| 批准重放 | 8 个原回执 | 1 | 1（不重复消费） | 0 | ≥8 |
| 源事件乱序 | 1 次成功、其余按已登记码拒绝 | 2（创建 + 一次失效） | 0 | 8 | ≥8 |
| 撤权后重放 | 8 个 `403001` | 1（仅前置成功写入） | 0 | 0 | ≥8 |

「0 业务写入」口径：解析全路径 `st.writes == 0`；撤权后重放与批准重放的 `writes` 不相对前置基线增加；仅版本切换与源事件失效按同事务生成一次新当前版本。测试夹具 `fakeStore`／`fakeAuthority` 加 `sync.Mutex` 只为保证计数与映射的并发安全，不模拟真实事务隔离级别，不替代 `KNOWLEDGE_TEST_POSTGRES_DSN` 下的三表事务复测。

### 门禁输出与候选默认关闭

`go test ./... -count=1`、`go vet ./...`、`go test -race ./... -count=1`、`python3 scripts/check_go_quality.py`（`violations: 0`、`chinese_comment_ratio: 1.000`、`max_function_lines: 71`）与 `openspec validate dashu-knowledge-dev --strict` 全部通过；本组涉及的 `cmd/knowledge`、`internal/application/context`、`internal/domain/context`、`internal/integration`、`internal/platform` 在 `-race` 下 `ok`，这些包 `-v` 输出共 292 条 `--- PASS`。`go test -v ./... -count=1` 的 `--- SKIP` 仍为 6 条，全部因缺 `KNOWLEDGE_TEST_POSTGRES_DSN`，不计为通过。候选开关默认关闭由 `TestGroupFiveKeepsCandidatesClosed`、`TestGatesAlwaysPending`、`TestCandidateRoutesNotRegistered` 与 `TestFacetRouteRegistration` 断言，台账仍为 `GATE_PENDING`。

## 第 7 组六项门禁输出（2026-12-31）

| # | 命令 | 结果 | 输出摘要 |
|---|---|---|---|
| 1 | `gofmt -l .` | 通过 | 无输出，退出码 0 |
| 2 | `python3 scripts/check_go_quality.py` | 通过 | `files: 77`、`lines: 10862`、`comments: 574`、`chinese_comments: 574`、`functions: 486`、`max_function_lines: 78`、`chinese_comment_ratio: 1.000 (min 0.30)`、`max_columns: 120`、`violations: 0`；新增 `check_table_driven` 统计 75 处 `t.Run`（下限 60）、禁用运行时打桩、反例循环必须展开为 `t.Run` |
| 3 | `go test ./... -count=1` | 通过 | 15 个包，其中 2 个 `[no test files]`，其余全部 `ok` |
| 4 | `go vet ./...` | 通过 | 无输出，退出码 0 |
| 5 | `go test -race ./... -count=1` | 通过 | 同上 15 个包，`ok` 覆盖并发装配与竞态路径 |
| 6 | `openspec validate dashu-knowledge-dev --strict` | 通过 | `Change 'dashu-knowledge-dev' is valid` |

静态检查反例：临时把 `MIN_TABLE_RUNS` 注入为 1000 时脚本输出 `violations: 1` 与 `table-driven t.Run count=75 below 1000` 并非零退出；恢复基线后重新为 `violations: 0`。`openspec status --change "dashu-knowledge-dev"` 显示 `Progress: 4/4 artifacts complete`。行宽 ≤120 列、函数 ≤80 行、中文有效注释 ≥30%、具名常量与表驱动断言均由脚本核验。

缺项或失败不得合并：任一门禁命令缺输出、`violations != 0`、存在未标注跳过用例或严格校验失败时，对应任务保持未勾选；6 条缺 `KNOWLEDGE_TEST_POSTGRES_DSN` 的 `--- SKIP` 仍单列，不以 `t.Skip`、单测或静态核对冒充通过。静态校验、隔离测试与 `openspec validate --strict` 只证明材料满足工具校验，不写成联签、真实联验或生产放行证据。

## 第 8 组门禁移交清单（合并所需）

变更 ID：`dashu-knowledge-dev`（schema `spec-driven`，正式归档目录 `openspec/changes/archive/2026-12-31-dashu-knowledge-dev`）。本清单是开发线门禁移交材料，「移交 ≠ 解除 ≠ 启用」；不写成联签、契约冻结、真实联验或生产放行证据，5 个增量规格不并入 `openspec/specs/` 主规格。

### 合并所需的 5 个增量规格链接

| 增量规格 | 链接 | 需求前缀 |
|---|---|---|
| 知识访问 API | [knowledge-access-api](../../openspec/changes/archive/2026-12-31-dashu-knowledge-dev/specs/knowledge-access-api/spec.md) | `KNDA` |
| 上下文解析 | [knowledge-context-resolve](../../openspec/changes/archive/2026-12-31-dashu-knowledge-dev/specs/knowledge-context-resolve/spec.md) | `KNDR` |
| 上下文维护 | [knowledge-context-maintenance](../../openspec/changes/archive/2026-12-31-dashu-knowledge-dev/specs/knowledge-context-maintenance/spec.md) | `KNDM` |
| 上下文持久化 | [knowledge-context-persistence](../../openspec/changes/archive/2026-12-31-dashu-knowledge-dev/specs/knowledge-context-persistence/spec.md) | `KNDP` |
| 宿主装配 | [knowledge-host-assembly](../../openspec/changes/archive/2026-12-31-dashu-knowledge-dev/specs/knowledge-host-assembly/spec.md) | `KNDH` |

### 校验输出

```
$ openspec validate dashu-knowledge-dev --strict
Change 'dashu-knowledge-dev' is valid
$ openspec status --change "dashu-knowledge-dev"
Progress: 4/4 artifacts complete
[x] proposal   [x] specs   [x] design   [x] tasks
All planning artifacts complete!
```

`openspec status` 显示全部制品完成只说明规划制品齐备，不等于任务勾选、联签或放行。六项 Go 门禁输出见上节；`gofmt -l .`、`python3 scripts/check_go_quality.py`、`go test ./... -count=1`、`go vet ./...`、`go test -race ./... -count=1` 与严格校验缺一不可。

最终态复跑（8.2／8.3 交付后）：`gofmt -l .` 无输出；静态脚本 `files: 77`、`lines: 11182`、`comments: 585`、`chinese_comments: 585`、`functions: 494`、`max_function_lines: 78`、`chinese_comment_ratio: 1.000`、`violations: 0`；`go test ./... -count=1`、`go vet ./...`、`go test -race ./... -count=1` 均覆盖 15 个包（2 个 `[no test files]`）全部通过；`openspec validate dashu-knowledge-dev --strict` 输出 `Change 'dashu-knowledge-dev' is valid`。6 条缺 `KNOWLEDGE_TEST_POSTGRES_DSN` 的 `--- SKIP` 仍单列，不计为通过。

### 8.2 台账复核结果

`internal/integration/layering_test.go` 的 `TestGroupEightConflictClassesRegistered`、`TestGroupEightGateRegisterStillPending`、`TestGroupEightNamingPilotAndAssembly`、`TestGroupEightFormalDocsReadOnly` 与 `TestGroupEightHandoffRegistered` 可重复复核：六类冲突逐类有登记内容／默认阻断／责任域／所需证据；`docs/gate-pending.md` 的 14 项与 `platform.CandidateIDs` 一一对应且状态恒为 `GATE_PENDING`，无条目提级或勾选；`database/knowledge/schema.sql` 唯一且无别名；试点常量与候选坐标仍标注为试点初值／候选；`production` 装配校验只证明可装配；候选开关与上下文类别默认关闭；5 个增量规格可读、代码不写正式文档或主规格。复核时 `git -C openspec status --porcelain` 无 `specs/` 条目；`dashu-document` 既有 `M`／`D` 按 C-09 不触碰、不归因、不作为证据。

`KNDM-02` 场景措辞与需求段的口径差异已按 `docs/conflict-register.md` C-10 登记：失效后列表按需求段过滤为合法空页、详情与撤权按 `404001` 隐藏，两类读均不泄露历史正文；裁定前不改规格正文、不以实现反推规范、不放宽隐藏读断言。

### 四级证据标注

| 等级 | 本变更材料 | 结论边界 |
|---|---|---|
| 模拟 | 表驱动反例、`httptest` 桩、静态核对、六项 Go 门禁与严格校验 | 只证明材料满足工具校验，不写成联签、真实联验或生产放行证据 |
| 真实组件集成 | 隔离 PostgreSQL 空库 + 三表事务/约束/`EXPLAIN` 入口 | 缺 `KNOWLEDGE_TEST_POSTGRES_DSN`，6 条用例跳过，未取得 |
| 隔离端到端 | 真实 Identity／源 ACL／RAGFlow／批准／源修订齐备的联调 | 未取得，属 `KN-G1`–`KN-G5` 首份交付物 |
| 正式验收 | `P0-14-*`／`P1-14-*`／`REL-11/12` 与责任域签认 | 全部 `GATE_PENDING`，不勾选、不提级 |

### 阻塞清单

- `KNOWLEDGE_TEST_POSTGRES_DSN` 未设置：6 条 `--- SKIP`，隔离空库同条件复测未取得（详见「跳过用例」与 `docs/fixture-blockers.md`）。
- `go1.24.0` arm64 原生同条件复测未取得：`go1.24.0 darwin/amd64` 下三项命令已复核通过（见「环境口径」），架构不同不构成同条件复测；本机 arm64 侧仅 `go1.27.5`，仍单列为阻塞，不手写替代校验结论。
- 独立恢复对账权威、逐操作受众/动作实际值、可信绑定事实、批准与源修订、精确正文复现、成果交接与收费模型计价上界：均属 `KN-G1`–`KN-G5` 门禁首份交付物，见 `docs/gate-pending.md`。
- C-10 列表/详情 `404001` 口径差异待契约联签方裁定；`PRODUCTION_SIGNOFF` 仍为 `GATE_PENDING`。
- `dashu-document` 既有未提交改动与 `openspec` 仓其他在途变更按 C-09 不归因、不作为证据。

以上门禁清单、静态校验、隔离联调入口与 `openspec validate --strict` 只作开发线材料，不构成责任域联签、真实联验或生产放行证据；`KN-G1`–`KN-G5`、`KDB-Q1/Q2/Q4/Q7`、`KDB-G1`–`G5`、`P0-14-*`／`P1-14-*`／`REL-11/12` 全部保持 `GATE_PENDING`。
