-- 大树企业知识服务上下文域空库基线（评审稿，非冻结）：本轮用户裁决库名 knowledge / CREATE SCHEMA knowledge。
-- 文件名统一为 schema.sql；代码目录按库名 knowledge/ 隔离；正式空库基线按 database/<工程标识>/<逻辑库>/<库名>.sql（库名取 Schema 名）。
-- 依据：大树总体技术方案 V3.5 §8/§11、大树企业知识服务技术方案-正式版-V1.0 §3/§5、大树企业上下文模块技术方案 V1.0（评审稿）§2、数据库设计规范 V1.1，以及 openspec/changes/archive/2026-12-29-dashu-knowledge-db/design.md 的 3 组 3 张目标表裁决。
-- 本轮用户授权见 KDB-09；库名 knowledge 属新的送审命名裁决，与 13 库归属映射、DCG Q3 名实不符及 12 部署单元的承接由 KDB-Q7 待签认，不写成第 14 个已登记逻辑库。
-- 正式空库入口为 database/<工程标识>/<逻辑库>/<库名>.sql（库名取 Schema 名），本文件不冒充初始化入口、不改 SERVICES/check_layout.py 登记、不参与通配执行、不启用候选。
-- 只含首版 3 张目标表（glossary_version、memory_version、context_operation）；条件候选（knowledge-access 最小引用映射）与不建表清单全部条目均不进入基线。
-- knowledge-access 零业务库；本文件只描述 context 域版本与公共持久命令事实，不含源原文、源 ACL、RAGFlow 索引、摘录、完整提示词或凭据。
-- 每个逻辑库独立执行；角色授权由 grants/ 按需配置。仅用于全新空库，不执行历史迁移、不回填、不冻结结构。
-- 本文件内全部对象限于 knowledge 单库 Schema，无跨库外键、JOIN、共享写账号或分布式事务。

SET statement_timeout = 0;
SET lock_timeout = 0;
SET idle_in_transaction_session_timeout = 0;
SET client_encoding = 'UTF8';
SET standard_conforming_strings = on;
SELECT pg_catalog.set_config('search_path', '', false);
SET check_function_bodies = false;
SET xmloption = content;
SET client_min_messages = warning;
SET row_security = off;

CREATE SCHEMA knowledge;

SET default_tablespace = '';
SET default_table_access_method = heap;

-- A · 词库版本 -------------------------------------------------------------

CREATE TABLE knowledge.glossary_version (
    -- 可信部署环境引用，用于环境隔离与作用域组合键；取值：最多 256 字符，必填，由受信服务上下文给出，不接受客户端自报。
    environment_ref varchar(256) NOT NULL,
    -- 可信租户标识，与环境和条目构成作用域；取值：最多 160 字符，必填，由受信服务上下文给出。
    tenant_id varchar(160) NOT NULL,
    -- 词库条目稳定标识，同一条目各版本共用；取值：不透明稳定字符串，最多 160 字符，必填，不可随纠正改写。
    entry_id varchar(160) NOT NULL,
    -- 条目版本标识，与 entry_id 联合唯一；取值：不透明稳定字符串，最多 160 字符，必填，纠正生成新版本不覆盖历史。
    version_id varchar(160) NOT NULL,
    -- 条目所属范围类型，决定提升与批准规则；取值：PERSONAL／TEAM／ENTERPRISE／PROJECT 之一，必填，个人范围不自动提升。
    scope_kind text NOT NULL,
    -- 条目所属范围稳定引用，与 scope_kind 共同限定可见范围；取值：最多 256 字符，必填，由可信服务上下文给出。
    scope_ref varchar(256) NOT NULL,
    -- 词库语言命名空间，用于同范围同语言词项唯一；取值：语言标签，最多 64 字符，必填，由业务契约校验格式。
    language varchar(64) NOT NULL,
    -- 原始词项，用于展示与维护回执；取值：最多 512 字符，必填，去首尾空白后由服务端写入。
    term varchar(512) NOT NULL,
    -- 规范化词项，唯一性判断依据；取值：最多 512 字符，必填，服务端按业务契约规范化，不以数据库约束替代。
    normalized_term varchar(512) NOT NULL,
    -- 词项含义，为有权主体的可召回正文；取值：文本，必填，失效后不得由普通读路径返回。
    definition text NOT NULL,
    -- 同义词列表，边界清晰的结构化声明；取值：jsonb 字符串数组，可空，数组形状由 CHECK 兜底、元素字符串由业务契约校验，不藏业务唯一键、授权字段或凭据。
    synonyms jsonb,
    -- 来源稳定引用，用于来源与版本一致校验；取值：最多 512 字符，必填，域外事实由权威 API 校验。
    source_ref varchar(512) NOT NULL,
    -- 权威版本摘要，用于精确版本证明；取值：sha256: 加 64 位小写十六进制，共 71 字符，必填，不与 content_digest 互代。
    digest varchar(71) NOT NULL,
    -- 当前版本标记，同一 entry 至多一个当前版本；取值：布尔，默认 false，必填，由同事务切换，布尔不用于表达未知。
    is_current boolean DEFAULT false NOT NULL,
    -- 版本生命周期状态；取值：ACTIVE 或 INVALIDATED，默认 ACTIVE，必填，失效保留最小元数据。
    state text DEFAULT 'ACTIVE' NOT NULL,
    -- 团队/企业/项目维护的适用批准引用；取值：最多 256 字符，可空，批准决定属权威域，本列只存稳定引用。
    approval_ref varchar(256),
    -- 失效时点，用于保留与恢复对账；取值：UTC timestamptz，可空，state 为 INVALIDATED 时必填。
    invalidated_at timestamptz,
    -- 创建时点，用于稳定排序与游标；取值：UTC timestamptz，默认 now()，必填。
    created_at timestamptz DEFAULT now() NOT NULL,
    -- 更新时点，用于条件写与审计意图同事务维护；取值：UTC timestamptz，默认 now()，必填。
    updated_at timestamptz DEFAULT now() NOT NULL,
    CONSTRAINT pk_glossary_version PRIMARY KEY (environment_ref, tenant_id, entry_id, version_id),
    CONSTRAINT ck_glossary_version_scope_kind CHECK (scope_kind IN ('PERSONAL', 'TEAM', 'ENTERPRISE', 'PROJECT')),
    CONSTRAINT ck_glossary_version_state CHECK (state IN ('ACTIVE', 'INVALIDATED')),
    CONSTRAINT ck_glossary_version_digest CHECK (digest ~ '^sha256:[0-9a-f]{64}$'),
    CONSTRAINT ck_glossary_version_synonyms CHECK (synonyms IS NULL OR jsonb_typeof(synonyms) = 'array'),
    CONSTRAINT ck_glossary_version_language CHECK (language <> ''),
    CONSTRAINT ck_glossary_version_normalized_term CHECK (normalized_term <> ''),
    CONSTRAINT ck_glossary_version_invalidated CHECK (state <> 'INVALIDATED' OR invalidated_at IS NOT NULL),
    CONSTRAINT ck_glossary_version_current_needs_active CHECK (NOT is_current OR state = 'ACTIVE')
);

COMMENT ON TABLE knowledge.glossary_version IS '上下文域词库实体与历史版本；entry_id 与 version_id 联合标识，同事务切换当前标记，纠正不覆盖历史，失效后历史正文不得由普通读返回';

CREATE UNIQUE INDEX uk_glossary_version_current
    ON knowledge.glossary_version (environment_ref, tenant_id, entry_id)
    WHERE is_current;

CREATE UNIQUE INDEX uk_glossary_version_active_term
    ON knowledge.glossary_version (environment_ref, tenant_id, scope_kind, scope_ref, language, normalized_term)
    WHERE state = 'ACTIVE';

CREATE INDEX idx_glossary_version_scope
    ON knowledge.glossary_version (environment_ref, tenant_id, scope_kind, scope_ref, language, state);

CREATE INDEX idx_glossary_version_created
    ON knowledge.glossary_version (environment_ref, tenant_id, created_at, entry_id);

CREATE INDEX idx_glossary_version_invalidated
    ON knowledge.glossary_version (invalidated_at, environment_ref, tenant_id, entry_id)
    WHERE invalidated_at IS NOT NULL;

-- B · 记忆版本 -------------------------------------------------------------

CREATE TABLE knowledge.memory_version (
    -- 可信部署环境引用，用于环境隔离与作用域组合键；取值：最多 256 字符，必填，由受信服务上下文给出，不接受客户端自报。
    environment_ref varchar(256) NOT NULL,
    -- 可信租户标识，与环境和条目构成作用域；取值：最多 160 字符，必填，由受信服务上下文给出。
    tenant_id varchar(160) NOT NULL,
    -- 记忆条目稳定标识，同一条目各版本共用；取值：不透明稳定字符串，最多 160 字符，必填，不可随纠正改写。
    entry_id varchar(160) NOT NULL,
    -- 条目版本标识，与 entry_id 联合唯一；取值：不透明稳定字符串，最多 160 字符，必填，纠正生成新版本不覆盖历史。
    version_id varchar(160) NOT NULL,
    -- 条目所属范围类型，决定提升与批准规则；取值：PERSONAL／TEAM／ENTERPRISE／PROJECT 之一，必填，个人记忆不自动晋升。
    scope_kind text NOT NULL,
    -- 条目所属范围稳定引用，与 scope_kind 共同限定可见范围；取值：最多 256 字符，必填，由可信服务上下文给出。
    scope_ref varchar(256) NOT NULL,
    -- 来源稳定引用，用于来源与版本一致校验；取值：最多 512 字符，可空，仅可信员工确认短文本分支允许省略，由业务契约校验。
    source_ref varchar(512),
    -- 受控外部内容引用，与 content 恰选其一；取值：最多 512 字符，可空，域外事实由权威 API 校验，不复制正文。
    content_ref varchar(512),
    -- 本域拥有的获准短文本，与 content_ref 恰选其一；取值：文本，可空，失效后不得由普通读返回，不存秘密或第三方敏感正文。
    content text,
    -- 所展示 content 的 UTF-8 字节摘要；取值：sha256: 加 64 位小写十六进制，共 71 字符，可空，content 非空时必填，格式独立校验，不与权威版本摘要互代。
    content_digest varchar(71),
    -- 权威版本摘要，用于精确版本证明与原 Ref 复核；取值：sha256: 加 64 位小写十六进制，共 71 字符，必填，不与 content_digest 互代。
    digest varchar(71) NOT NULL,
    -- 置信度依据，十进制字符串表达以免浮点歧义；取值：0..1 十进制字符串（如 0.75），必填，由业务契约校验格式与上限。
    confidence text NOT NULL,
    -- 记忆有效期上限；取值：UTC RFC 3339 对应的 UTC timestamptz，必填，EXPIRED 由在线权威与业务契约判定，不以本地时钟冒充撤权。
    expires_at timestamptz NOT NULL,
    -- 当前版本标记，同一 entry 至多一个当前版本；取值：布尔，默认 false，必填，由同事务切换，布尔不用于表达未知。
    is_current boolean DEFAULT false NOT NULL,
    -- 版本生命周期状态；取值：ACTIVE／INVALIDATED／EXPIRED，默认 ACTIVE，必填，失效保留最小元数据。
    state text DEFAULT 'ACTIVE' NOT NULL,
    -- 可信源失效事件坐标，仅受信源权威提供；取值：最多 160 字符，可空，自报无效且不以事件替代在线验权，同一非空坐标在本域由部分唯一索引去重。
    source_event_id varchar(160),
    -- 团队/企业/项目维护的适用批准引用；取值：最多 256 字符，可空，批准决定属权威域，本列只存稳定引用。
    approval_ref varchar(256),
    -- 失效时点，用于保留与恢复对账；取值：UTC timestamptz，可空，state 为 INVALIDATED 时必填。
    invalidated_at timestamptz,
    -- 创建时点，用于稳定排序与游标；取值：UTC timestamptz，默认 now()，必填。
    created_at timestamptz DEFAULT now() NOT NULL,
    -- 更新时点，用于条件写与审计意图同事务维护；取值：UTC timestamptz，默认 now()，必填。
    updated_at timestamptz DEFAULT now() NOT NULL,
    CONSTRAINT pk_memory_version PRIMARY KEY (environment_ref, tenant_id, entry_id, version_id),
    CONSTRAINT ck_memory_version_scope_kind CHECK (scope_kind IN ('PERSONAL', 'TEAM', 'ENTERPRISE', 'PROJECT')),
    CONSTRAINT ck_memory_version_state CHECK (state IN ('ACTIVE', 'INVALIDATED', 'EXPIRED')),
    CONSTRAINT ck_memory_version_content_xor CHECK ((content IS NULL) <> (content_ref IS NULL)),
    CONSTRAINT ck_memory_version_content_digest CHECK (content IS NULL OR (content_digest IS NOT NULL AND content_digest ~ '^sha256:[0-9a-f]{64}$')),
    CONSTRAINT ck_memory_version_content_digest_format CHECK (content_digest IS NULL OR content_digest ~ '^sha256:[0-9a-f]{64}$'),
    CONSTRAINT ck_memory_version_digest CHECK (digest ~ '^sha256:[0-9a-f]{64}$'),
    CONSTRAINT ck_memory_version_confidence CHECK (confidence ~ '^(0(\.[0-9]+)?|1(\.0+)?)$'),
    CONSTRAINT ck_memory_version_invalidated CHECK (state <> 'INVALIDATED' OR invalidated_at IS NOT NULL),
    CONSTRAINT ck_memory_version_current_needs_active CHECK (NOT is_current OR state = 'ACTIVE')
);

COMMENT ON TABLE knowledge.memory_version IS '上下文域记忆实体与历史版本；个人记忆不自动晋升，纠正与失效须验权，失效保留最小元数据且历史正文不得由普通读召回';

CREATE UNIQUE INDEX uk_memory_version_current
    ON knowledge.memory_version (environment_ref, tenant_id, entry_id)
    WHERE is_current;

CREATE INDEX idx_memory_version_scope_expiry
    ON knowledge.memory_version (environment_ref, tenant_id, scope_kind, scope_ref, state, expires_at);

CREATE INDEX idx_memory_version_created
    ON knowledge.memory_version (environment_ref, tenant_id, created_at, entry_id);

CREATE UNIQUE INDEX uk_memory_version_source_event
    ON knowledge.memory_version (environment_ref, tenant_id, source_event_id)
    WHERE source_event_id IS NOT NULL;

CREATE INDEX idx_memory_version_invalidated
    ON knowledge.memory_version (invalidated_at, environment_ref, tenant_id, entry_id)
    WHERE invalidated_at IS NOT NULL;

CREATE INDEX idx_memory_version_expiry
    ON knowledge.memory_version (expires_at, environment_ref, tenant_id, entry_id)
    WHERE state = 'ACTIVE';

-- C · 公共持久命令与恢复意图 -------------------------------------------------

CREATE TABLE knowledge.context_operation (
    -- 可信部署环境引用，用于环境隔离与作用域组合键；取值：最多 256 字符，必填，由受信服务上下文给出，不接受客户端自报。
    environment_ref varchar(256) NOT NULL,
    -- 可信租户标识，与环境和操作构成作用域；取值：最多 160 字符，必填，由受信服务上下文给出。
    tenant_id varchar(160) NOT NULL,
    -- 本域持久命令稳定标识，也是原键查证坐标；取值：不透明稳定字符串，最多 160 字符，必填，不换键重发。
    operation_id varchar(160) NOT NULL,
    -- 持久命令类别，决定幂等作用域与状态迁移；取值：GLOSSARY_CREATE／GLOSSARY_UPDATE／GLOSSARY_INVALIDATE／MEMORY_CREATE／MEMORY_CORRECTION／MEMORY_INVALIDATION／RECOVERY_INTENT 之一，必填。
    kind text NOT NULL,
    -- 命令结果状态，区分成功、已确认拒绝与未知；取值：PENDING／CONFIRMED／REJECTED／RECONCILING 之一，默认 PENDING，必填，CONFIRMED 须有持久回执。
    state text DEFAULT 'PENDING' NOT NULL,
    -- 关联条目稳定引用，与 version_id 成对出现；取值：最多 160 字符，可空，只存稳定引用不建跨表外键。
    entry_id varchar(160),
    -- 关联版本稳定引用，与 entry_id 成对出现；取值：最多 160 字符，可空，精确版本由条件写与权威 API 复核。
    version_id varchar(160),
    -- 可信调用者稳定主体引用，参与幂等键域；取值：最多 160 字符，必填，不存员工令牌、短期委托或凭据明文。
    actor_ref varchar(160) NOT NULL,
    -- 原幂等键，持久写命令必填；取值：1–128 ASCII 字符，必填，X-Request-ID 不得用作本列取值。
    idempotency_key varchar(128) NOT NULL,
    -- 服务端保护的规范化请求摘要，用于同键异参判定；取值：sha256: 加 64 位小写十六进制，共 71 字符，必填，不存请求正文。
    request_digest varchar(71) NOT NULL,
    -- 可重放稳定回执，供同键同参恢复原 200/201；取值：jsonb，可空，不含凭据、令牌或敏感正文，不藏业务唯一键。
    receipt jsonb,
    -- 脱敏最小审计意图，与状态同事务写入；取值：文本，可空，审计结果归审计域 API 消费，技术 Trace 不参与审计生成。
    audit_intent text,
    -- 技术追踪引用，用于排障不影响验权；取值：最多 256 字符，可空，与业务审计分离。
    trace_ref varchar(256),
    -- 确有外部副作用时的原调用标识，只作查证坐标；取值：最多 160 字符，可空，与 external_input_digest 成对出现。
    external_call_id varchar(160),
    -- 原调用输入摘要，用于未知结果查证不重组正文；取值：sha256: 加 64 位小写十六进制，共 71 字符，可空，与外部调用标识成对出现。
    external_input_digest varchar(71),
    -- 创建时点，用于稳定排序与保留窗口复核；取值：UTC timestamptz，默认 now()，必填。
    created_at timestamptz DEFAULT now() NOT NULL,
    -- 更新时点，用于查证与结算同事务维护；取值：UTC timestamptz，默认 now()，必填。
    updated_at timestamptz DEFAULT now() NOT NULL,
    CONSTRAINT pk_context_operation PRIMARY KEY (environment_ref, tenant_id, operation_id),
    CONSTRAINT uk_context_operation_idempotency UNIQUE (environment_ref, tenant_id, actor_ref, kind, idempotency_key),
    CONSTRAINT ck_context_operation_kind CHECK (kind IN ('GLOSSARY_CREATE', 'GLOSSARY_UPDATE', 'GLOSSARY_INVALIDATE', 'MEMORY_CREATE', 'MEMORY_CORRECTION', 'MEMORY_INVALIDATION', 'RECOVERY_INTENT')),
    CONSTRAINT ck_context_operation_state CHECK (state IN ('PENDING', 'CONFIRMED', 'REJECTED', 'RECONCILING')),
    CONSTRAINT ck_context_operation_confirmed_receipt CHECK (state <> 'CONFIRMED' OR receipt IS NOT NULL),
    CONSTRAINT ck_context_operation_request_digest CHECK (request_digest ~ '^sha256:[0-9a-f]{64}$'),
    CONSTRAINT ck_context_operation_entry_pair CHECK ((entry_id IS NULL AND version_id IS NULL) OR (entry_id IS NOT NULL AND version_id IS NOT NULL)),
    CONSTRAINT ck_context_operation_external_pair CHECK ((external_call_id IS NULL AND external_input_digest IS NULL) OR (external_call_id IS NOT NULL AND external_input_digest IS NOT NULL)),
    CONSTRAINT ck_context_operation_external_digest CHECK (external_input_digest IS NULL OR external_input_digest ~ '^sha256:[0-9a-f]{64}$')
);

COMMENT ON TABLE knowledge.context_operation IS '上下文域公共持久命令、原键、请求摘要、稳定回执、最小审计意图与确有外部副作用的恢复查证坐标；不是 entry 主表、清单表或全局事件账本';

CREATE INDEX idx_context_operation_by_entry
    ON knowledge.context_operation (environment_ref, tenant_id, entry_id, version_id, state);

CREATE INDEX idx_context_operation_created
    ON knowledge.context_operation (environment_ref, tenant_id, created_at, operation_id);

CREATE INDEX idx_context_operation_retention
    ON knowledge.context_operation (created_at, environment_ref, tenant_id, operation_id)
    WHERE state IN ('CONFIRMED', 'REJECTED');
