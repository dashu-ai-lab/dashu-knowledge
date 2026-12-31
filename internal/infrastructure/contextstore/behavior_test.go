package contextstore

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"testing"
)

// TestWithinCommitsAndRollsBack 事务能力由用例划边界：失败必须整笔回滚。
func TestWithinCommitsAndRollsBack(t *testing.T) {
	db := openTestDB(t)
	ctx := testContext(t)
	reset(t, db, ctx)
	store, err := New(db)
	if err != nil {
		t.Fatal(err)
	}
	if err = store.Within(ctx, func(u *Unit) error {
		return u.CreateGlossary(ctx, glossaryRow("gle-01", "ver-01"))
	}); err != nil {
		t.Fatal(err)
	}
	// 同事务切换当前版本：只留一个当前标记，历史行不覆盖。
	if err = store.Within(ctx, func(u *Unit) error {
		row := glossaryRow("gle-01", "ver-02")
		row.Term, row.NormalizedTerm = "发布", "发布"
		return u.CreateGlossary(ctx, row)
	}); err != nil {
		t.Fatal(err)
	}
	var total, current int
	if err = db.QueryRowContext(ctx, `SELECT count(*), count(*) FILTER (WHERE is_current)
		FROM knowledge.glossary_version`).Scan(&total, &current); err != nil {
		t.Fatal(err)
	}
	if total != 2 || current != 1 {
		t.Fatalf("版本切换不符: 总%d 当前%d", total, current)
	}
	wantRollback := errors.New("用例拒绝提交")
	if err = store.Within(ctx, func(u *Unit) error {
		if err := u.CreateMemory(ctx, memoryRow("mem-01", "ver-01", "")); err != nil {
			return err
		}
		return wantRollback
	}); !errors.Is(err, wantRollback) {
		t.Fatalf("事务未回传用例错误: %v", err)
	}
	var mem int
	if err = db.QueryRowContext(ctx, `SELECT count(*) FROM knowledge.memory_version`).Scan(&mem); err != nil {
		t.Fatal(err)
	}
	if mem != 0 {
		t.Fatal("失败事务仍留下了记忆版本")
	}
}

// TestOperationByKeyAndConfirm 原键查证与 CONFIRMED 同事务回执可恢复原结果。
func TestOperationByKeyAndConfirm(t *testing.T) {
	db := openTestDB(t)
	ctx := testContext(t)
	reset(t, db, ctx)
	store, err := New(db)
	if err != nil {
		t.Fatal(err)
	}
	row := operationRow("op-01", "key-01", validDigest, nil)
	row.State = "PENDING"
	if err = store.Within(ctx, func(u *Unit) error {
		if err := u.PutOperation(ctx, row); err != nil {
			return err
		}
		return u.ConfirmOperation(ctx, testEnv, testTenant, "op-01",
			[]byte(`{"code":0,"data":{"entry_id":"mem-01"}}`), "创建记忆")
	}); err != nil {
		t.Fatal(err)
	}
	got, err := store.OperationByKey(ctx, testEnv, testTenant, testActor, row.Kind, row.IdempotencyKey)
	if err != nil {
		t.Fatal(err)
	}
	if got.State != "CONFIRMED" || !strings.Contains(string(got.Receipt), "mem-01") ||
		got.AuditIntent != "创建记忆" {
		t.Fatalf("原键查证结果不符: %+v", got)
	}
	if err = store.Within(ctx, func(u *Unit) error {
		return u.MarkReconciling(ctx, testEnv, testTenant, "op-01")
	}); err != nil {
		t.Fatal(err)
	}
	got, err = store.OperationByKey(ctx, testEnv, testTenant, testActor, row.Kind, row.IdempotencyKey)
	if err != nil || got.State != "CONFIRMED" {
		t.Fatalf("已知已确认状态不得被清除: %+v / %v", got, err)
	}
}

// TestCleanupExplainUsesLeadingIndexes 代表性计划命中前导索引且不新增表。
func TestCleanupExplainUsesLeadingIndexes(t *testing.T) {
	db := openTestDB(t)
	db.SetMaxOpenConns(1)
	ctx := testContext(t)
	reset(t, db, ctx)
	if _, err := db.ExecContext(ctx, `SET enable_seqscan = off`); err != nil {
		t.Fatal(err)
	}
	store, err := New(db)
	if err != nil {
		t.Fatal(err)
	}
	before := tableCount(t, db, ctx)
	for _, q := range CleanupQueries {
		t.Run(q.Name, func(t *testing.T) {
			plan, err := store.Explain(ctx, q)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(plan, q.LeadingIndex) {
				t.Fatalf("清理计划未命中前导索引 %s: %s", q.LeadingIndex, plan)
			}
			if strings.Contains(plan, "Seq Scan") {
				t.Fatalf("清理计划出现全表扫描: %s", plan)
			}
		})
	}
	if after := tableCount(t, db, ctx); after != before {
		t.Fatalf("清理路径新增了表: %d -> %d", before, after)
	}
}

func tableCount(t *testing.T, db *sql.DB, ctx context.Context) int {
	t.Helper()
	var n int
	if err := db.QueryRowContext(ctx,
		`SELECT count(*) FROM pg_tables WHERE schemaname = 'knowledge'`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}
