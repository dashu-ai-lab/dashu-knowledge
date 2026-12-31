# GATE_PENDING 台账与候选开关清单

本清单是 `dashu-knowledge-dev` 的开发线登记，与 `docs/conflict-register.md` 配套。所有条目状态固定为 `GATE_PENDING`、默认关闭；代码交付、静态校验、隔离测试与 `openspec validate --strict` 都不提级为联签、契约冻结、真实联验或生产放行。**移交 ≠ 解除 ≠ 启用**。

| 候选／门禁 | 登记内容 | 默认关闭行为 | 责任域 | 状态 |
|---|---|---|---|---|
| `KN_G1_AUDIENCE` | 逐操作受众值、动作枚举、委托签发与验真、错误投影及旧调用清单 | 受众/动作只由配置注入且缺项拒启，不硬编码已签发值、不转发桌面令牌 | Knowledge／Identity／BFF | `GATE_PENDING` |
| `KN_G2_BINDING` | 可信绑定权威、资源修订与组合取证、批准绑定与源事件线规 | 缺绑定阻断、不切当前版；批准消费未知只按原键查证 | Engine／Harness／Definition／资源管理／Knowledge | `GATE_PENDING` |
| `KN_G3_EVIDENCE` | 精确正文复现、摘要覆盖范围与 `excerpt`／候选 `content` 字节等同规则 | 版本相同也不推断正文相同，缺证不复用受限内容 | Knowledge／源／运行端 | `GATE_PENDING` |
| `KN_G4_HANDOFF` | `task-materials` 逐 slot 来源、接收主体与读回证据、成果 A0 门禁回签 | 交接候选默认禁用，无法证明独立披露即阻断 | Harness／Engine／成果／源 | `GATE_PENDING` |
| `KN_G5_CANDIDATES` | 候选启用与收费模型受管路由、计价上界、归因与原调用查证 | 三项候选/路线保持关闭，不作业务原键查证、不静默截断必需材料 | Knowledge／Identity／Higress／计量／控制面 | `GATE_PENDING` |
| `CONTEXT_CANDIDATES` | 10 项企业上下文候选（1 项只读解析 + 9 项词库/记忆维护） | `KNOWLEDGE_ENABLE_CONTEXT_CANDIDATES` 缺省 `false`，不注册、不生成生产客户端 | 契约联签方、Knowledge | `GATE_PENDING` |
| `TASK_MATERIALS_HANDOFF` | `GET /internal/v1/task-materials` 知识来源交接候选 | `KNOWLEDGE_ENABLE_TASK_MATERIALS` 缺省 `false`，不替代 BFF 公开聚合 | 控制面／任务中心／材料权威 | `GATE_PENDING` |
| `BILLED_RETRIEVAL_MODEL` | 收费 Embedding/Rerank/生成模型出站、受管网关与计价归因 | `BilledModel` 拒绝启用，不接收厂商密钥或费用预算字段、不换键重发 | Knowledge／Higress／Identity／计量 | `GATE_PENDING` |
| `RETRIEVAL_PILOT_VALUES` | 阈值 0.2、关键词/语义权重 0.7/0.3、候选窗口 20 | 只作具名试点初值注入，不作为准确率承诺或冻结值 | Knowledge／RAGFlow／验收 | `GATE_PENDING` |
| `IDENTITY_VERIFY_COORDINATE` | Identity 验真路径 `/internal/v1/identity/verifications` 与逐操作动作实际值 | 候选坐标，缺登记即拒绝启动、不回落旧受众 | Identity／Knowledge | `GATE_PENDING` |
| `KDB_Q_QUESTIONS` | `KDB-Q1/Q2/Q4/Q7` 库名归属、`context_operation` 表名与 `fk_count=0` | 不代责任域取值、不切换仓储、不改 DDL 正文 | 数据库负责人、规格维护方 | `GATE_PENDING` |
| `KDB_G_GATES` | `KDB-G1`–`G5` 空库结构与恢复门禁 | 不以评审稿 SQL 代替结构冻结，不执行生产初始化/回填 | 数据库负责人、验收责任域 | `GATE_PENDING` |
| `RELEASE_CASES` | `P0-14-*`、`P1-14-*`、`REL-11/12` 验收 Case | 不勾选、不提级，静态核对不写成联验结论 | 联合评审方、发布责任域 | `GATE_PENDING` |
| `PRODUCTION_SIGNOFF` | `production` 装配后的真实联验与生产放行 | 装配校验通过只证明可装配，不放宽候选开关、不签发放行证据 | 联合评审方、发布责任域 | `GATE_PENDING` |

## 代码侧断言

`internal/platform/gates.go` 登记同一组候选 ID 与固定状态，`gates_test.go` 用表驱动 `t.Run` 断言：每个候选默认关闭、显式启用请求不改变状态、`CandidateRoutes()` 为空、状态恒为 `GATE_PENDING`，并核对台账与代码清单标识一致。台账与代码清单必须同步修改，任何一侧单独开启都视为越权提级。

## 复核口径

- 候选路由注册仍以 `cmd/knowledge/routes.go` 的 `EnableContextCandidates`／`EnableTaskMaterialsHandoff` 两个开关为唯一入口，二者缺省 `false`。
- 13 项宿主目录仍按主分册 §2 无重复登记；候选默认关闭不等于目录缺项，显式开启只在隔离环境执行。
- 首份交付物（受众/动作实际值、可信绑定事实、批准与源修订、精确正文复现、成果交接、收费模型计价上界、检索配置冻结值、空库初始化与角色围栏）由责任域签认方给出，本变更不代签。
