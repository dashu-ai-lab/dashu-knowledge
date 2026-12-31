# 宿主目录与只读契约核对

本文件按 `design.md` D8/D9、增量规格 `KNDH-02`／`KNDH-03` 与任务 4.4 记录 13 项宿主目录、`openapi.knowledge-v1-review.yaml` 只读静态核对结果与差异。评审稿正文与正式方案不改写出；静态核对不是契约冻结、真实联验或生产放行证据。

## 13 项 `(method, path)` 目录（主分册 §2 口径）

| 序号 | 方法与目标路径 | 操作键 | 契约状态 | 默认注册 |
|---|---|---|---|---|
| 1 | `POST /internal/v1/knowledge/retrievals` | `retrieveAuthorizedKnowledge` | 原评审迁移 | 是 |
| 2 | `GET /internal/v1/knowledge/citations/{citation_id}` | `readAuthorizedCitation` | 原评审迁移 | 是 |
| 3 | `POST /internal/v1/contexts/resolve` | `resolveContext` | 新私有只读候选 | 否 |
| 4 | `GET /internal/v1/glossary-entries` | `listGlossaryEntries` | 新私有候选 | 否 |
| 5 | `POST /internal/v1/glossary-entries` | `createGlossaryEntry` | 新私有候选 | 否 |
| 6 | `GET /internal/v1/glossary-entries/{entry_id}` | `readGlossaryEntry` | 新私有候选 | 否 |
| 7 | `PATCH /internal/v1/glossary-entries/{entry_id}` | `updateGlossaryEntry` | 新私有候选 | 否 |
| 8 | `POST /internal/v1/memory-entries` | `createMemoryEntry` | 新私有候选 | 否 |
| 9 | `GET /internal/v1/memory-entries` | `listMemoryEntries` | 新私有候选 | 否 |
| 10 | `GET /internal/v1/memory-entries/{entry_id}` | `readMemoryEntry` | 新私有候选 | 否 |
| 11 | `POST /internal/v1/memory-entries/{entry_id}/corrections` | `correctMemoryEntry` | 新私有候选 | 否 |
| 12 | `POST /internal/v1/memory-entries/{entry_id}/invalidations` | `invalidateMemoryEntry` | 新私有候选 | 否 |
| 13 | `GET /internal/v1/task-materials` | `readTaskMaterials` | 交接增量候选 | 否 |

目录与 `cmd/knowledge/routes.go` 的 `Catalog`、`allOperations` 逐项一致，按方法和路径去重且限于 `/internal/v1`；`catalogErrors()` 与 `TestCatalogMatchesOperations`／`TestFacetRouteRegistration` 断言缺省仅 2 项可达、显式开启后 13 项可达，不注册公开 `/api/v2`、模块独立监听或 `/internal/v1/diagnostic-links`。

## OpenAPI 迁移评审稿只读核对（4.4）

基准：`dashu-knowledge/openapi.knowledge-v1-review.yaml`（评审稿，非冻结）。由 `internal/knowledge-access/contract_catalog_test.go:TestReviewContractStaticCheck` 可重复执行。

| 核对项 | 结果 |
|---|---|
| 路径 | `servers.url: /internal/v1` + 2 项相对路径：`/knowledge/retrievals`、`/knowledge/citations/{citation_id}` |
| `operationId` | 恰 2 项：`retrieveAuthorizedKnowledge`、`readAuthorizedCitation` |
| 请求/响应字段 | `resource_ids`、`query`、`project_ref`、`limit`、`next_cursor`、`citation_id`、`source_ref`、`fragment_ref`、`updated_at`、`digest` 齐备 |
| 已登记错误码 | `400001`／`400002`／`400003`／`401001`／`401002`／`403001`／`404001`／`502001`／`503002`／`503003`／`504001`，满足 `floor(code/1000)==HTTP` |
| 旧 Governance 别名 | `knowledge_base_refs`、`top_k`、`governance-knowledge-access`、`citation_ref`、`snippet`、`query_id`、`Hit` 均无命中 |
| 公开投影 | `retrieveKnowledge`（`knowledge.retrieve`）与 `readCitation`（`knowledge.citation.read`）；公开动作不等于已登记私有动作 |

## 差异登记（不静默改写）

| 编号 | 差异 | 归属 |
|---|---|---|
| CT-01 | 主分册 §3 的 `../../../dashu-ai-services/knowledge/dashu-knowledge/openapi.knowledge-v1-review.yaml` 链接已失效，实际文件在 `dashu-knowledge/` | 方案命名与目录冲突（C-01） |
| CT-02 | 上下文 10 项与 `task-materials` 交接候选未纳入机器稿，不提前登记生产路由 | 门禁冲突（`KN-G5`） |
| CT-03 | 知识访问附件 §6.1 `400003` 条件栏未单列「确证不兼容组合」，行为段已明确，按 `KN-G2` 同步 | 协议冲突（C-03） |
| CT-04 | 评审稿仍标「评审稿、非冻结」，私有契约与逐操作受众/动作实际值待联签 | 版本状态冲突（`PRODUCTION_SIGNOFF`） |

## 证据等级

静态核对属「模拟」级材料，只证明材料满足工具校验；候选默认关闭、`docs/gate-pending.md` 全部条目仍为 `GATE_PENDING`，不勾选 `P0-14-*`／`P1-14-*`／`REL-11/12`。
