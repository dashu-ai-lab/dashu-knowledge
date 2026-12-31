// Package integration 提供可重复执行的隔离联调入口，不伪造外部权威成功。
// 证据等级：真实组件集成（隔离 PostgreSQL 空库 + 本域应用用例），非正式权威事实或生产验收。
package integration

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	contextapp "github.com/dashu-ai-lab/dashu-knowledge/internal/application/context"
	contextdomain "github.com/dashu-ai-lab/dashu-knowledge/internal/domain/context"
	"github.com/dashu-ai-lab/dashu-knowledge/internal/infrastructure/contextstore"
	"github.com/dashu-ai-lab/dashu-knowledge/internal/platform/specconst"

	_ "github.com/jackc/pgx/v5/stdlib"
)

// 隔离联调所需的环境与候选开关名称集中声明，便于重复执行。
const (
	dsnEnv        = "KNOWLEDGE_TEST_POSTGRES_DSN"
	candidatesEnv = "KNOWLEDGE_ENABLE_CONTEXT_CANDIDATES"
	requestID     = "integration-knowledge-01"
)

// testAuthority 是隔离范围内的测试专用权威夹具，可显式撤权，不冒充正式权威。
type testAuthority struct{ revoked bool }

func (a *testAuthority) Verify(context.Context, contextapp.Scope, string) error {
	if a.revoked {
		return specconst.Forbidden
	}
	return nil
}

func (a *testAuthority) ConsumeApproval(context.Context, contextapp.Scope, string, string) error {
	return nil
}

func (a *testAuthority) VerifySourceRevision(context.Context, contextapp.Scope, string, string) error {
	return nil
}

func (a *testAuthority) VerifyBinding(ctx context.Context, s contextapp.Scope,
	_, _, _ string) error {
	return a.Verify(ctx, s, "")
}

func (a *testAuthority) CurrentPolicy(context.Context, contextapp.Scope) (string, string, error) {
	return "policy-integration", "2027-01-01T00:00:00Z", nil
}

// blockedKnowledge 显式登记知识检索联调阻塞，不返回伪造的引用或空成功。
type blockedKnowledge struct{}

func (blockedKnowledge) ResolveKnowledge(context.Context, contextapp.Scope,
	[]contextdomain.Ref, string, int) ([]contextdomain.ContextItem, error) {
	return nil, specconst.DependencyDown
}

func scope() contextapp.Scope {
	return contextapp.Scope{Environment: "env-integration", Tenant: "tenant-integration",
		Actor: "alice"}
}

func cmd(key string) contextapp.Command {
	return contextapp.Command{Key: key, Digest: contextapp.DigestOf([]byte(key))}
}

func reset(t *testing.T, db *sql.DB, ctx context.Context) {
	t.Helper()
	if _, err := db.ExecContext(ctx, `TRUNCATE knowledge.glossary_version,
		knowledge.memory_version, knowledge.context_operation`); err != nil {
		t.Fatal(err)
	}
}

func glossaryInput() contextdomain.GlossaryCreate {
	return contextdomain.GlossaryCreate{ScopeKind: contextdomain.ScopePersonal,
		ScopeRef: "alice", Language: "zh-CN", Term: "部署", Definition: "部署说明",
		Synonyms: []string{"发布"}, SourceRef: contextdomain.Ref{ID: "source-01",
			VersionID: "ver-01", Digest: specconst.DigestPrefix + strings.Repeat("a", specconst.DigestHexLen)}}
}

// TestIsolatedIntegration 从统一入口执行准备、业务调用、状态回读、断言与收尾。
func TestIsolatedIntegration(t *testing.T) {
	dsn := os.Getenv(dsnEnv)
	if dsn == "" {
		t.Skipf("精确阻塞：未登记 %s，无法准备隔离 PostgreSQL 空库；不伪造联调成功", dsnEnv)
	}
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), specconst.RequestDeadline)
	defer cancel()
	reset(t, db, ctx)
	defer reset(t, db, ctx)
	store, err := contextstore.New(db)
	if err != nil {
		t.Fatal(err)
	}
	adapter, err := contextstore.NewAdapter(store)
	if err != nil {
		t.Fatal(err)
	}
	auth := &testAuthority{}
	svc, err := contextapp.New(adapter, auth)
	if err != nil {
		t.Fatal(err)
	}
	resolveSvc, err := contextapp.NewResolve(svc, auth, blockedKnowledge{},
		map[string]bool{contextdomain.KindGlossary: true})
	if err != nil {
		t.Fatal(err)
	}
	created, err := svc.CreateGlossary(ctx, scope(), cmd("key-create-01"), glossaryInput())
	if err != nil || created.ETag == "" || created.EntryID == "" {
		t.Fatalf("创建词库失败: %+v / %v", created, err)
	}
	entry, tag, err := svc.GetGlossary(ctx, scope(), created.EntryID)
	if err != nil || entry.State != contextdomain.StateActive || tag != created.ETag {
		t.Fatalf("状态回读不符: %+v / %s / %v", entry, tag, err)
	}
	patch := cmd("key-patch-01")
	patch.IfMatch = `"` + tag + `"`
	text := "更新后的说明"
	updated, err := svc.PatchGlossary(ctx, scope(), created.EntryID, patch,
		contextdomain.GlossaryPatch{Definition: &text})
	if err != nil || updated.ETag == tag {
		t.Fatalf("条件写未切换版本: %+v / %v", updated, err)
	}
	var current int
	if err = db.QueryRowContext(ctx, `SELECT count(*) FROM knowledge.glossary_version
		WHERE is_current`).Scan(&current); err != nil || current != 1 {
		t.Fatalf("唯一当前版本被破坏: %d / %v", current, err)
	}
	replay, err := svc.CreateGlossary(ctx, scope(), cmd("key-create-01"), glossaryInput())
	if err != nil || !sameReceipt(replay.Receipt, created.Receipt) {
		t.Fatalf("原键重放未恢复原回执: %s / %v", replay.Receipt, err)
	}
	auth.revoked = true
	if _, err = svc.CreateGlossary(ctx, scope(), cmd("key-create-01"), glossaryInput()); err != specconst.Forbidden {
		t.Fatalf("撤权后重放未阻断: %v", err)
	}
	auth.revoked = false
	resolved, err := resolveSvc.Resolve(ctx, scope(), contextdomain.ResolveInput{
		ContextKind: contextdomain.ContextTask, ContextRef: "task-01",
		Kinds: []string{contextdomain.KindGlossary}, ResourceRefs: []contextdomain.Ref{},
		Query: "部署手册"})
	if err != nil || resolved.PolicyRevision == "" {
		t.Fatalf("只读解析失败: %+v / %v", resolved, err)
	}
	logEvidence(t, db, ctx)
}

// sameReceipt 按语义比较回执；jsonb 会规范化键序与空白，不要求字节相同。
func sameReceipt(a, b []byte) bool {
	var left, right any
	if json.Unmarshal(a, &left) != nil || json.Unmarshal(b, &right) != nil {
		return false
	}
	return reflect.DeepEqual(left, right)
}

// logEvidence 记录请求号、操作号、断言与精确阻塞，不宣称门禁销项。
func logEvidence(t *testing.T, db *sql.DB, ctx context.Context) {
	t.Helper()
	rows, err := db.QueryContext(ctx, `SELECT operation_id, kind, state, request_digest
		FROM knowledge.context_operation ORDER BY operation_id`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var id, kind, state, digest string
		if err = rows.Scan(&id, &kind, &state, &digest); err != nil {
			t.Fatal(err)
		}
		t.Logf("请求号=%s 操作号=%s 类别=%s 状态=%s 原摘要=%s", requestID, id, kind, state, digest[:16])
	}
	blockers := []string{
		"KN-G1–KN-G5 外部授权与身份动作联签未销项，检索→引用读回链路按失败关闭登记阻塞",
		"收费检索模型路线未验收，不发起收费出站，不伪造模型额度或计量回执",
		"正式权威环境与角色重授未具备，隔离夹具不冒充正式权威事实",
		"KDB-Q1/Q2/Q4/Q7 与 KDB-G1–G5 仍为 GATE_PENDING，不执行生产 DDL/回填",
	}
	for _, item := range blockers {
		t.Logf("精确阻塞：%s", item)
	}
	if os.Getenv(candidatesEnv) != "true" {
		t.Logf("候选路由未显式开启（%s != true），本轮不执行候选路径联调", candidatesEnv)
	}
	fmt.Printf("隔离联调入口=%s 证据等级=真实组件集成 时间=%s\n", requestID,
		time.Now().UTC().Format(time.RFC3339))
}

// TestIsolatedIntegrationEntryRegistersBlockers 核对可重复入口、四级证据与精确阻塞登记。
func TestIsolatedIntegrationEntryRegistersBlockers(t *testing.T) {
	cases := []struct {
		path   string
		tokens []string
	}{
		{"internal/integration/entry_test.go", []string{
			`dsnEnv        = "KNOWLEDGE_TEST_POSTGRES_DSN"`,
			`t.Skipf("精确阻塞：未登记 %s`, "logEvidence", "证据等级=真实组件集成",
			"blockedKnowledge", "KN-G1–KN-G5", "KDB-Q1/Q2/Q4/Q7"}},
		{"docs/fixture-blockers.md", []string{"模拟", "真实组件集成", "隔离端到端", "正式验收",
			"独立于待恢复副本的权威恢复日志", "未设置", "KNOWLEDGE_TEST_POSTGRES_DSN",
			"`t.Skip` 一律不计入通过"}},
		{"docs/evidence-baseline.md", []string{"跳过用例（不计为通过）", "--- SKIP",
			"KNOWLEDGE_TEST_POSTGRES_DSN"}},
	}
	for _, c := range cases {
		t.Run(c.path, func(t *testing.T) {
			raw, err := os.ReadFile(filepath.Join(repoRoot, c.path))
			if err != nil {
				t.Fatal(err)
			}
			for _, token := range c.tokens {
				if !strings.Contains(string(raw), token) {
					t.Fatalf("%s 缺少登记项: %s", c.path, token)
				}
			}
		})
	}
	// 缺 DSN 时只登记阻塞；单测、静态核对与 t.Skip 均不冒充正式验收。
	if os.Getenv(dsnEnv) != "" {
		t.Logf("已登记 %s，隔离联调入口按真实组件集成等级执行", dsnEnv)
		return
	}
	raw, err := os.ReadFile(filepath.Join(repoRoot, "docs/fixture-blockers.md"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "未取得") || !strings.Contains(string(raw), "GATE_PENDING") {
		t.Fatal("缺 DSN 或独立对账权威未登记为未取得的门禁材料")
	}
	if strings.Contains(string(raw), "正式验收已通过") {
		t.Fatal("静态登记不得把隔离结果写成正式验收")
	}
}
