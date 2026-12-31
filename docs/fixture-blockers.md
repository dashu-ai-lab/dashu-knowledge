# 外部夹具、跳过用例与证据等级登记

本文件按 `design.md` D12 与增量规格 `KNDP-02`／`KNDH-06` 登记 `dashu-knowledge-dev` 的外部夹具缺口，逐条给出条件、证据等级与复测命令。缺项不得勾选完成，也不得以 `t.Skip`、单测或静态核对冒充真实组件集成、隔离端到端或正式验收。

## 证据等级口径

| 等级 | 含义 | 本变更已有材料 |
|---|---|---|
| 模拟 | 领域假端口、httptest 桩与表驱动反例 | 检索/引用/解析/维护/限额/传输各组单测 |
| 真实组件集成 | 隔离 PostgreSQL 空库 + 本域真实仓储/用例 | 需 `KNOWLEDGE_TEST_POSTGRES_DSN`，当前 6 条跳过 |
| 隔离端到端 | 真实外部权威（Identity／源 ACL／RAGFlow／批准／源修订）齐备的联调 | 未取得，属 `KN-G1`–`KN-G5` 门禁首份交付物 |
| 正式验收 | `P0-14-*`／`P1-14-*`／`REL-11/12` 与责任域签认 | 全部 `GATE_PENDING`，不勾选 |

## 逐条登记

| 夹具／条件 | 影响的用例或能力 | 当前状态 | 证据等级 | 复测命令／所需材料 |
|---|---|---|---|---|
| `KNOWLEDGE_TEST_POSTGRES_DSN` | `TestWithinCommitsAndRollsBack`、`TestOperationByKeyAndConfirm`、`TestSQLConstraintsRejectInvalidVersions`、`TestSQLConstraintsRejectInvalidCommands`、`TestCleanupExplainUsesLeadingIndexes` | 未设置，5 条 `--- SKIP` | 模拟（静态断言与领域用例） | `cd dashu-knowledge && KNOWLEDGE_TEST_POSTGRES_DSN='host=... dbname=...' go test ./... -count=1` |
| `KNOWLEDGE_TEST_POSTGRES_DSN` + 候选开关 | `internal/integration.TestIsolatedIntegration` | 未设置，1 条 `--- SKIP` | 模拟（`testAuthority`／`blockedKnowledge` 显式登记阻塞） | 同上，并显式开启 `KNOWLEDGE_ENABLE_CONTEXT_CANDIDATES`；仍不得冒充正式权威事实 |
| 独立于待恢复副本的权威恢复日志 | `KNDP-02` 恢复对账至当前水位、缺口范围不可读 | 未取得 | 模拟（索引与清理查询静态核对） | 责任域提供连续恢复事实后按 `KDB-G*` 门禁实测，不复活旧正文 |
| 逐操作受众/动作验真回执与可信绑定权威 | `KN-G1`／`KN-G2`、`KNDA-01`、Identity 候选坐标 | 未取得 | 模拟（httptest 表驱动反例） | 联签登记单 + 在线验权回执 |
| 批准权威、源修订与精确正文复现 | `KN-G2`／`KN-G3`、`KNDM-01` | 未取得 | 模拟（原键/条件写/源事件反例） | 固定正反样本、摘要覆盖范围与字节等同规则 |
| 成果交接逐 slot 来源与读回证据 | `KN-G4`、`task-materials` 交接候选 | 未取得 | 模拟（候选默认关闭断言） | 成果 A0 门禁回签与分片水位 |
| 受管收费模型出口、计量准入与计价上界 | `KN-G5`、`KNDA-03` | 未取得 | 模拟（`BilledModel` 拒绝启用反例） | 受管路由/归因/计价验收后另评 |
| `go1.24.0` 工具链（arm64 原生） | 全量 `go test`／`go vet`／`go test -race` 同条件复测 | amd64 侧 `go1.24.0` 三项已复跑通过，arm64 原生 `go1.24.0` 未取得；本机 arm64 侧为 `go1.27.5` | 当前工具链结果单列，不提级 | 由发布责任域按冻结基线在 arm64 原生环境复测 |

## 复核口径

- `t.Skip` 一律不计入通过；`docs/evidence-baseline.md` 记录跳过用例数量与命令输出。
- 两套工具链口径见 `docs/evidence-baseline.md`「环境口径」；amd64 复核结果不替代 arm64 原生同条件复测。
- 静态契约核对、OpenAPI 评审稿对照与 `openspec validate --strict` 只证明材料满足工具校验，不提级为组件集成、端到端或正式验收。
- `docs/gate-pending.md` 的门禁状态不因夹具补齐或代码交付提级；首份交付物由责任域签认方给出。
