package contextstore

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/dashu-ai-lab/dashu-knowledge/internal/platform"
	"github.com/dashu-ai-lab/dashu-knowledge/internal/platform/specconst"

	"github.com/jackc/pgx/v5/pgconn"
)

// 隔离空库正反例只作设计侧自洽证据，不代表生产同条件复测或结构冻结。
const (
	testDSNEnv      = "KNOWLEDGE_TEST_POSTGRES_DSN"
	uniqueViolation = "23505"
	checkViolation  = "23514"
	validDigest     = "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	invalidDigest   = "digest-without-sha256"
	testEnv         = "env-test"
	testTenant      = "tenant-test"
	testActor       = "actor-test"
	insertRawGloss  = `INSERT INTO knowledge.glossary_version (
		environment_ref, tenant_id, entry_id, version_id, scope_kind, scope_ref, language,
		term, normalized_term, definition, source_ref, digest, is_current, state)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14)`
	insertRawMemory = `INSERT INTO knowledge.memory_version (
		environment_ref, tenant_id, entry_id, version_id, scope_kind, scope_ref, content,
		content_digest, digest, confidence, expires_at, is_current, state, source_event_id)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11::timestamptz,$12,$13,$14)`
	insertRawOperation = `INSERT INTO knowledge.context_operation (
		environment_ref, tenant_id, operation_id, kind, state, actor_ref,
		idempotency_key, request_digest, receipt)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9::jsonb)`
)

func openTestDB(t *testing.T) *sql.DB {
	t.Helper()
	dsn := os.Getenv(testDSNEnv)
	if dsn == "" {
		t.Skip("需要隔离 PostgreSQL 空库 DSN，不执行生产 DDL 或回填")
	}
	db, err := sql.Open(pgxDriver, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func testContext(t *testing.T) context.Context {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	t.Cleanup(cancel)
	return ctx
}

func reset(t *testing.T, db *sql.DB, ctx context.Context) {
	t.Helper()
	_, err := db.ExecContext(ctx, `TRUNCATE knowledge.glossary_version, knowledge.memory_version,
		knowledge.context_operation`)
	if err != nil {
		t.Fatal(err)
	}
}

func wantSQLState(t *testing.T, err error, code string) {
	t.Helper()
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != code {
		t.Fatalf("期望 SQLSTATE %s，实际 %v", code, err)
	}
}

func glossaryRow(entry, version string) GlossaryRow {
	return GlossaryRow{Environment: testEnv, Tenant: testTenant, EntryID: entry,
		VersionID: version, ScopeKind: "TEAM", ScopeRef: "team-01", Language: "zh-CN",
		Term: "部署", NormalizedTerm: "部署", Definition: "部署说明", SourceRef: "source-01",
		Digest: validDigest, Current: true, State: "ACTIVE"}
}

func memoryRow(entry, version, event string) MemoryRow {
	return MemoryRow{Environment: testEnv, Tenant: testTenant, EntryID: entry,
		VersionID: version, ScopeKind: "PERSONAL", ScopeRef: "alice", Content: "短文本",
		ContentDigest: validDigest, Digest: validDigest, Confidence: "0.75",
		ExpiresAt: "2027-01-01T00:00:00Z", Current: true, State: "ACTIVE", SourceEventID: event}
}

func operationRow(id, key, digest string, receipt []byte) OperationRow {
	return OperationRow{Environment: testEnv, Tenant: testTenant, OperationID: id,
		Kind: "MEMORY_CREATE", State: "CONFIRMED", ActorRef: testActor,
		IdempotencyKey: key, RequestDigest: digest, Receipt: receipt}
}

// TestSQLConstraintsRejectInvalidVersions 覆盖双当前版本、双 ACTIVE 词项与非法摘要。
func TestSQLConstraintsRejectInvalidVersions(t *testing.T) {
	db := openTestDB(t)
	ctx := testContext(t)
	cases := []struct {
		name, code string
		run        func(context.Context, *sql.DB) error
	}{
		{"双当前版本", uniqueViolation, func(c context.Context, d *sql.DB) error {
			g := glossaryRow("gle-01", "ver-01")
			if _, err := d.ExecContext(c, insertRawGloss, g.Environment, g.Tenant, g.EntryID,
				g.VersionID, g.ScopeKind, g.ScopeRef, g.Language, g.Term, g.NormalizedTerm,
				g.Definition, g.SourceRef, g.Digest, true, g.State); err != nil {
				return err
			}
			_, err := d.ExecContext(c, insertRawGloss, g.Environment, g.Tenant, g.EntryID,
				"ver-02", g.ScopeKind, g.ScopeRef, g.Language, g.Term, g.NormalizedTerm,
				g.Definition, g.SourceRef, g.Digest, true, g.State)
			return err
		}},
		{"双 ACTIVE 词项", uniqueViolation, func(c context.Context, d *sql.DB) error {
			_, err := d.ExecContext(c, `INSERT INTO knowledge.glossary_version (
				environment_ref, tenant_id, entry_id, version_id, scope_kind, scope_ref, language,
				term, normalized_term, definition, source_ref, digest)
				SELECT environment_ref, tenant_id, entry_id, 'ver-02', scope_kind, scope_ref,
				language, term, normalized_term, definition, source_ref, digest
				FROM knowledge.glossary_version LIMIT 1`)
			return err
		}},
		{"非法摘要", checkViolation, func(c context.Context, d *sql.DB) error {
			g := glossaryRow("gle-bad", "ver-01")
			g.Digest = invalidDigest
			_, err := d.ExecContext(c, insertRawGloss, g.Environment, g.Tenant, g.EntryID,
				g.VersionID, g.ScopeKind, g.ScopeRef, g.Language, g.Term, g.NormalizedTerm,
				g.Definition, g.SourceRef, g.Digest, true, g.State)
			return err
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			reset(t, db, ctx)
			if c.name == "双 ACTIVE 词项" {
				if _, err := db.ExecContext(ctx, insertRawGloss, testEnv, testTenant, "gle-01",
					"ver-01", "TEAM", "team-01", "zh-CN", "部署", "部署", "部署说明",
					"source-01", validDigest, true, "ACTIVE"); err != nil {
					t.Fatal(err)
				}
			}
			wantSQLState(t, c.run(ctx, db), c.code)
		})
	}
}

// TestSQLConstraintsRejectInvalidCommands 覆盖 CONFIRMED 无回执、重复事件与同键异参。
func TestSQLConstraintsRejectInvalidCommands(t *testing.T) {
	db := openTestDB(t)
	ctx := testContext(t)
	cases := []struct {
		name, code string
		run        func(context.Context, *sql.DB) error
	}{
		{"CONFIRMED 无回执", checkViolation, func(c context.Context, d *sql.DB) error {
			r := operationRow("op-01", "key-01", validDigest, nil)
			_, err := d.ExecContext(c, insertRawOperation, r.Environment, r.Tenant,
				r.OperationID, r.Kind, r.State, r.ActorRef, r.IdempotencyKey,
				r.RequestDigest, nil)
			return err
		}},
		{"重复可信源事件", uniqueViolation, func(c context.Context, d *sql.DB) error {
			m := memoryRow("mem-01", "ver-01", "event-01")
			args := []any{m.Environment, m.Tenant, m.EntryID, m.VersionID, m.ScopeKind,
				m.ScopeRef, m.Content, m.ContentDigest, m.Digest, m.Confidence,
				m.ExpiresAt, m.Current, m.State, m.SourceEventID}
			if _, err := d.ExecContext(c, insertRawMemory, args...); err != nil {
				return err
			}
			args[2], args[3], args[13] = "mem-02", "ver-01", "event-01"
			_, err := d.ExecContext(c, insertRawMemory, args...)
			return err
		}},
		{"同键异参", uniqueViolation, func(c context.Context, d *sql.DB) error {
			r := operationRow("op-01", "key-01", validDigest, []byte(`{"code":0}`))
			_, err := d.ExecContext(c, insertRawOperation, r.Environment, r.Tenant,
				r.OperationID, r.Kind, r.State, r.ActorRef, r.IdempotencyKey,
				r.RequestDigest, r.Receipt)
			if err != nil {
				return err
			}
			_, err = d.ExecContext(c, insertRawOperation, r.Environment, r.Tenant,
				"op-02", r.Kind, r.State, r.ActorRef, r.IdempotencyKey,
				"sha256:bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb", r.Receipt)
			return err
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			reset(t, db, ctx)
			wantSQLState(t, c.run(ctx, db), c.code)
		})
	}
}

// TestStoreFaultCarriesCode 核对仓储内部错误一律带登记错误码与描述。
func TestStoreFaultCarriesCode(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want specconst.Fault
		keep bool
	}{
		{"无错误", nil, 0, true},
		{"无行哨兵由适配层转码", sql.ErrNoRows, 0, true},
		{"驱动无码错误", errors.New("连接被拒绝"), specconst.DatabaseDown, false},
		{"上下文超时", context.DeadlineExceeded, specconst.UpstreamTimeout, false},
		{"上下文取消", context.Canceled, specconst.UpstreamTimeout, false},
		{"已登记错误码透传", specconst.ConflictState, specconst.ConflictState, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := storeFault(c.err)
			if c.keep {
				if got != c.err {
					t.Fatalf("原样哨兵被改写: %v", got)
				}
				return
			}
			f := platform.FaultOf(got)
			if f != c.want || got == nil || got.Error() == "" ||
				!strings.Contains(got.Error(), strconv.Itoa(int(f))) {
				t.Fatalf("仓储错误缺错误码或描述: %v", got)
			}
		})
	}
	t.Run("用例原因链附加错误码", func(t *testing.T) {
		cause := errors.New("用例拒绝提交")
		got := withFault(cause, specconst.DatabaseDown)
		if !errors.Is(got, cause) || platform.FaultOf(got) != specconst.DatabaseDown ||
			!strings.Contains(got.Error(), strconv.Itoa(int(specconst.DatabaseDown))) {
			t.Fatalf("原因链缺错误码: %v", got)
		}
	})
}

// 评审稿唯一 SQL 入口与静态计数基线；改动正文须先按 KDB-Q4 重新裁决。
const (
	schemaPath      = "../../../database/knowledge/schema.sql"
	schemaDatabase  = "../../../database"
	schemaSHA256    = "25f4ac1f0f6fd6c33e0711aeff5c409fe8b4fd675705b1fcd7319aa5cebc45b4"
	schemaTables    = 3
	schemaColumns   = 56
	schemaUniqueIdx = 4
	schemaIndexes   = 10
	schemaChecks    = 24
	schemaComments  = 3
)

// hasChinese 判断注释行是否含汉字，用于逐字段中文注释核对。
func hasChinese(s string) bool {
	for _, r := range s {
		if r >= '\u4e00' && r <= '\u9fff' {
			return true
		}
	}
	return false
}

// TestSchemaReviewBaselineUnchanged 只读核对评审稿状态、三表计数与唯一 SQL 入口。
func TestSchemaReviewBaselineUnchanged(t *testing.T) {
	raw, err := os.ReadFile(schemaPath)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(raw)
	if hex.EncodeToString(sum[:]) != schemaSHA256 {
		t.Fatal("DDL 正文被改写，需先按 KDB-Q4 裁决重新基线")
	}
	text := string(raw)
	if !strings.Contains(text, "评审稿，非冻结") || !strings.Contains(text, "不回填") {
		t.Fatal("评审稿与非冻结状态标记缺失")
	}
	counts := []struct {
		name, token string
		want        int
	}{
		{"三表", "CREATE TABLE", schemaTables},
		{"唯一索引", "CREATE UNIQUE INDEX", schemaUniqueIdx},
		{"普通索引", "CREATE INDEX", schemaIndexes},
		{"检查约束", "CHECK (", schemaChecks},
		{"表注释", "COMMENT ON", schemaComments},
		{"零外键", "FOREIGN KEY", 0},
		{"零主键外新增表", "ALTER TABLE", 0},
	}
	for _, c := range counts {
		t.Run(c.name, func(t *testing.T) {
			if got := strings.Count(text, c.token); got != c.want {
				t.Fatalf("%s=%d 期望=%d", c.token, got, c.want)
			}
		})
	}
	for _, forbidden := range []string{"INSERT INTO", "DELETE FROM", "UPDATE ", "GRANT "} {
		if strings.Contains(text, forbidden) {
			t.Fatalf("评审稿含初始化或回填语句: %s", forbidden)
		}
	}
	missing, columns := 0, 0
	lines, inside := strings.Split(text, "\n"), false
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "CREATE TABLE") {
			inside = true
			continue
		}
		if inside && trimmed == ");" {
			inside = false
			continue
		}
		if !inside || trimmed == "" || strings.HasPrefix(trimmed, "--") ||
			strings.HasPrefix(trimmed, "CONSTRAINT") {
			continue
		}
		columns++
		if i == 0 || !strings.HasPrefix(strings.TrimSpace(lines[i-1]), "--") ||
			!hasChinese(lines[i-1]) {
			missing++
		}
	}
	if columns != schemaColumns || missing != 0 {
		t.Fatalf("逐字段中文注释缺漏=%d 字段=%d 期望=%d/0", missing, columns, schemaColumns)
	}
	entries := []string{}
	if err = filepath.WalkDir(schemaDatabase, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !entry.IsDir() && strings.HasSuffix(entry.Name(), ".sql") {
			entries = append(entries, filepath.Base(path))
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0] != "schema.sql" {
		t.Fatalf("SQL 入口不唯一或存在 <库名>.sql 别名: %v", entries)
	}
}

// TestCleanupQueryLeadingIndexOrder 静态核对清理条件与前导索引同序，缺 DSN 也可复验。
func TestCleanupQueryLeadingIndexOrder(t *testing.T) {
	raw, err := os.ReadFile(schemaPath)
	if err != nil {
		t.Fatal(err)
	}
	ddl := string(raw)
	source, err := os.ReadFile("cleanup.go")
	if err != nil {
		t.Fatal(err)
	}
	code := string(source)
	cases := []struct {
		name, condition, order string
	}{
		{"失效词库", "invalidated_at IS NOT NULL AND invalidated_at < $1",
			"invalidated_at, environment_ref, tenant_id, entry_id"},
		{"失效记忆", "invalidated_at IS NOT NULL AND invalidated_at < $1",
			"invalidated_at, environment_ref, tenant_id, entry_id"},
		{"过期记忆", "state = 'ACTIVE' AND expires_at < $1",
			"expires_at, environment_ref, tenant_id, entry_id"},
		{"保留窗口命令", "state IN ('CONFIRMED', 'REJECTED') AND created_at < $1",
			"created_at, environment_ref, tenant_id, operation_id"},
	}
	for _, q := range CleanupQueries {
		t.Run(q.Name, func(t *testing.T) {
			matched := false
			for _, c := range cases {
				if c.name != q.Name {
					continue
				}
				matched = true
				if !strings.Contains(q.SQL, c.condition) ||
					!strings.Contains(q.SQL, "ORDER BY "+c.order) {
					t.Fatalf("清理条件或排序与前导索引不同序: %s", q.SQL)
				}
				if !strings.Contains(ddl, "CREATE INDEX "+q.LeadingIndex) &&
					!strings.Contains(ddl, "CREATE UNIQUE INDEX "+q.LeadingIndex) {
					t.Fatalf("schema.sql 缺少前导索引: %s", q.LeadingIndex)
				}
				if !strings.Contains(ddl, "("+c.order+")") {
					t.Fatalf("前导索引列顺序不符: %s", q.LeadingIndex)
				}
			}
			if !matched {
				t.Fatalf("清理查询未登记条件顺序: %s", q.Name)
			}
		})
	}
	for _, forbidden := range []string{"DELETE FROM", "INSERT INTO", "pg_restore", "CREATE TABLE"} {
		if strings.Contains(code, forbidden) {
			t.Fatalf("清理路径含新增表、删除或回填语句: %s", forbidden)
		}
	}
	if strings.Count(ddl, "CREATE TABLE") != schemaTables {
		t.Fatal("清理核对期间新增了表")
	}
	// EXPLAIN 只在隔离空库上采样，不得写为生产同条件复测。
	if !strings.Contains(code, "EXPLAIN (COSTS OFF)") ||
		!strings.Contains(code, "隔离空库") {
		t.Fatal("代表性计划入口或证据等级标注缺失")
	}
}
