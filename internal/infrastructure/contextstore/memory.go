package contextstore

import (
	"context"
	"database/sql"
)

// 记忆 SQL 只写本域可证事实；content 与 content_ref 互斥由 CHECK 兜底。
const (
	insertMemory = `INSERT INTO knowledge.memory_version (
		environment_ref, tenant_id, entry_id, version_id, scope_kind, scope_ref, source_ref,
		content_ref, content, content_digest, digest, confidence, expires_at, is_current,
		state, source_event_id, approval_ref, invalidated_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13::timestamptz,$14,$15,$16,$17,$18::timestamptz)`
	demoteMemory = `UPDATE knowledge.memory_version
		SET is_current = false, state = 'INVALIDATED', invalidated_at = now(), updated_at = now()
		WHERE environment_ref = $1 AND tenant_id = $2 AND entry_id = $3 AND is_current`
	selectMemoryCurrent = `SELECT entry_id, version_id, scope_kind, scope_ref, content_ref,
		content, content_digest, digest, confidence, expires_at, state, created_at
		FROM knowledge.memory_version
		WHERE environment_ref = $1 AND tenant_id = $2 AND entry_id = $3 AND is_current`
	listMemory = `SELECT entry_id, version_id, scope_kind, scope_ref, content_ref,
		content, content_digest, digest, confidence, expires_at, state, created_at
		FROM knowledge.memory_version
		WHERE environment_ref = $1 AND tenant_id = $2 AND scope_kind = $3
		AND scope_ref = $4 AND state = 'ACTIVE' AND created_at >= $5
		ORDER BY created_at, entry_id LIMIT $6`
)

// MemoryRow 是可写入的记忆版本快照；正文与引用恰一由数据库约束复核。
type MemoryRow struct {
	Environment, Tenant, EntryID, VersionID, ScopeKind, ScopeRef      string
	SourceRef, ContentRef, Content, ContentDigest, Digest, Confidence string
	ExpiresAt, State, SourceEventID, ApprovalRef                      string
	Current                                                           bool
	InvalidatedAt                                                     *string
}

// MemoryView 是只读记忆投影，摘要与正文摘要分开保留。
type MemoryView struct {
	EntryID, VersionID, ScopeKind, ScopeRef, ContentRef, Content   string
	ContentDigest, Digest, Confidence, ExpiresAt, State, CreatedAt string
}

// CreateMemory 在同事务内切换当前标记并追加新版本，不改写历史正文。
func (u *Unit) CreateMemory(ctx context.Context, row MemoryRow) error {
	if err := u.exec(ctx, demoteMemory, row.Environment, row.Tenant, row.EntryID); err != nil {
		return err
	}
	return u.exec(ctx, insertMemory, row.values()...)
}

func (row MemoryRow) values() []any {
	return []any{row.Environment, row.Tenant, row.EntryID, row.VersionID, row.ScopeKind,
		row.ScopeRef, nullableText(row.SourceRef), nullableText(row.ContentRef),
		nullableText(row.Content), nullableText(row.ContentDigest), row.Digest,
		row.Confidence, row.ExpiresAt, row.Current, row.State,
		nullableText(row.SourceEventID), nullableText(row.ApprovalRef), row.InvalidatedAt}
}

func scanMemory(rows *sql.Rows) (MemoryView, error) {
	var out MemoryView
	var ref, content, contentDigest sql.NullString
	err := rows.Scan(&out.EntryID, &out.VersionID, &out.ScopeKind, &out.ScopeRef,
		&ref, &content, &contentDigest, &out.Digest, &out.Confidence,
		&out.ExpiresAt, &out.State, &out.CreatedAt)
	out.ContentRef, out.Content, out.ContentDigest = ref.String, content.String, contentDigest.String
	return out, storeFault(err)
}

// CurrentMemory 按作用域读取唯一当前版本，失效历史正文不由普通读返回。
func (s *Store) CurrentMemory(ctx context.Context, env, tenant, entry string) (MemoryView, error) {
	var out MemoryView
	rows, err := s.query(ctx, selectMemoryCurrent, env, tenant, entry)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	if !rows.Next() {
		return out, sql.ErrNoRows
	}
	return scanMemory(rows)
}

// ListMemory 按范围与时间下界读取有效版本，条数上限由调用方注入。
func (s *Store) ListMemory(ctx context.Context, env, tenant, kind, ref, since string,
	limit int) ([]MemoryView, error) {
	rows, err := s.query(ctx, listMemory, env, tenant, kind, ref, since, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []MemoryView{}
	for rows.Next() {
		item, err := scanMemory(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, storeFault(rows.Err())
}
