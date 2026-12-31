package contextstore

import (
	"context"
	"database/sql"
)

// 词库 SQL 只写权威列；created_at/updated_at 由默认值与同事务维护。
const (
	insertGlossary = `INSERT INTO knowledge.glossary_version (
		environment_ref, tenant_id, entry_id, version_id, scope_kind, scope_ref, language,
		term, normalized_term, definition, synonyms, source_ref, digest, is_current, state,
		approval_ref, invalidated_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11::jsonb,$12,$13,$14,$15,$16,$17::timestamptz)`
	demoteGlossary = `UPDATE knowledge.glossary_version
		SET is_current = false, state = 'INVALIDATED', invalidated_at = now(), updated_at = now()
		WHERE environment_ref = $1 AND tenant_id = $2 AND entry_id = $3 AND is_current`
	selectGlossaryCurrent = `SELECT entry_id, version_id, scope_kind, scope_ref, language, term,
		definition, synonyms, source_ref, digest, state, created_at
		FROM knowledge.glossary_version
		WHERE environment_ref = $1 AND tenant_id = $2 AND entry_id = $3 AND is_current`
	listGlossary = `SELECT entry_id, version_id, scope_kind, scope_ref, language, term,
		definition, synonyms, source_ref, digest, state, created_at
		FROM knowledge.glossary_version
		WHERE environment_ref = $1 AND tenant_id = $2 AND scope_kind = $3
		AND scope_ref = $4 AND state = 'ACTIVE' AND created_at >= $5
		ORDER BY created_at, entry_id LIMIT $6`
)

// GlossaryRow 是可写入的词库版本快照，不含请求正文或凭据。
type GlossaryRow struct {
	Environment, Tenant, EntryID, VersionID, ScopeKind, ScopeRef, Language  string
	Term, NormalizedTerm, Definition, SourceRef, Digest, State, ApprovalRef string
	Synonyms                                                                []byte
	Current                                                                 bool
	InvalidatedAt                                                           *string
}

// GlossaryView 是仓储给出的只读词库版本投影，不携带失效历史正文。
type GlossaryView struct {
	EntryID, VersionID, ScopeKind, ScopeRef, Language, Term string
	Definition, SourceRef, Digest, State, CreatedAt         string
	Synonyms                                                []byte
}

// CreateGlossary 在同事务内切换当前标记并追加新版本，不覆盖历史行。
func (u *Unit) CreateGlossary(ctx context.Context, row GlossaryRow) error {
	if err := u.exec(ctx, demoteGlossary, row.Environment, row.Tenant, row.EntryID); err != nil {
		return err
	}
	return u.exec(ctx, insertGlossary, row.values()...)
}

// values 保持 INSERT 参数顺序与列名一一对应，避免调用点散落位置参数。
func (row GlossaryRow) values() []any {
	return []any{row.Environment, row.Tenant, row.EntryID, row.VersionID, row.ScopeKind,
		row.ScopeRef, row.Language, row.Term, row.NormalizedTerm, row.Definition,
		nullableJSON(row.Synonyms), row.SourceRef, row.Digest, row.Current, row.State,
		nullableText(row.ApprovalRef), row.InvalidatedAt}
}

func nullableJSON(raw []byte) any {
	if len(raw) == 0 {
		return nil
	}
	return raw
}

func nullableText(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func scanGlossary(rows *sql.Rows) (GlossaryView, error) {
	var out GlossaryView
	err := rows.Scan(&out.EntryID, &out.VersionID, &out.ScopeKind, &out.ScopeRef,
		&out.Language, &out.Term, &out.Definition, &out.Synonyms,
		&out.SourceRef, &out.Digest, &out.State, &out.CreatedAt)
	return out, storeFault(err)
}

// CurrentGlossary 按作用域读取唯一当前版本；无行由调用方判定为不可见。
func (s *Store) CurrentGlossary(ctx context.Context, env, tenant, entry string) (GlossaryView, error) {
	var out GlossaryView
	rows, err := s.query(ctx, selectGlossaryCurrent, env, tenant, entry)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	if !rows.Next() {
		return out, sql.ErrNoRows
	}
	return scanGlossary(rows)
}

// ListGlossary 按范围与时间下界读取有效版本，条数上限由调用方注入。
func (s *Store) ListGlossary(ctx context.Context, env, tenant, kind, ref, since string,
	limit int) ([]GlossaryView, error) {
	rows, err := s.query(ctx, listGlossary, env, tenant, kind, ref, since, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []GlossaryView{}
	for rows.Next() {
		item, err := scanGlossary(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, storeFault(rows.Err())
}
