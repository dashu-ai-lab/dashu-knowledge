package contextstore

import (
	"context"
	"database/sql"
)

// 原键作用域由 uk_context_operation_idempotency 兜底，同键异参不由仓储静默覆盖。
const (
	insertOperation = `INSERT INTO knowledge.context_operation (
		environment_ref, tenant_id, operation_id, kind, state, entry_id, version_id,
		actor_ref, idempotency_key, request_digest, receipt, audit_intent, trace_ref,
		external_call_id, external_input_digest)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11::jsonb,$12,$13,$14,$15)`
	selectOperationByKey = `SELECT operation_id, kind, state, entry_id, version_id, actor_ref,
		idempotency_key, request_digest, receipt, audit_intent, trace_ref,
		external_call_id, external_input_digest, created_at
		FROM knowledge.context_operation
		WHERE environment_ref = $1 AND tenant_id = $2 AND actor_ref = $3
		AND kind = $4 AND idempotency_key = $5`
	confirmOperation = `UPDATE knowledge.context_operation
		SET state = 'CONFIRMED', receipt = $4::jsonb, audit_intent = $5, updated_at = now()
		WHERE environment_ref = $1 AND tenant_id = $2 AND operation_id = $3`
	reconcileOperation = `UPDATE knowledge.context_operation
		SET state = 'RECONCILING', updated_at = now()
		WHERE environment_ref = $1 AND tenant_id = $2 AND operation_id = $3
		AND state = 'PENDING'`
)

// OperationRow 是持久命令的写入快照；回执缺省由 CONFIRMED CHECK 拒绝。
type OperationRow struct {
	Environment, Tenant, OperationID, Kind, State string
	EntryID, VersionID, ActorRef, IdempotencyKey  string
	RequestDigest, AuditIntent, TraceRef          string
	ExternalCallID, ExternalInputDigest           string
	Receipt                                       []byte
}

// OperationView 是原键查证结果，供同键同参恢复与未知结果核对。
type OperationView struct {
	OperationID, Kind, State, EntryID, VersionID, ActorRef string
	IdempotencyKey, RequestDigest, AuditIntent, TraceRef   string
	ExternalCallID, ExternalInputDigest, CreatedAt         string
	Receipt                                                []byte
}

// PutOperation 与版本切换同事务落命令；不保存请求正文或凭据。
func (u *Unit) PutOperation(ctx context.Context, row OperationRow) error {
	return u.exec(ctx, insertOperation, row.values()...)
}

// ConfirmOperation 同事务写入状态、可重放回执与脱敏审计意图。
func (u *Unit) ConfirmOperation(ctx context.Context, env, tenant, id string,
	receipt []byte, audit string) error {
	return u.exec(ctx, confirmOperation, env, tenant, id, nullableJSON(receipt), nullableText(audit))
}

// MarkReconciling 只把 PENDING 转为查证中，已知未决不被清除。
func (u *Unit) MarkReconciling(ctx context.Context, env, tenant, id string) error {
	return u.exec(ctx, reconcileOperation, env, tenant, id)
}

func (row OperationRow) values() []any {
	return []any{row.Environment, row.Tenant, row.OperationID, row.Kind, row.State,
		nullableText(row.EntryID), nullableText(row.VersionID), row.ActorRef,
		row.IdempotencyKey, row.RequestDigest, nullableJSON(row.Receipt),
		nullableText(row.AuditIntent), nullableText(row.TraceRef),
		nullableText(row.ExternalCallID), nullableText(row.ExternalInputDigest)}
}

// OperationByKey 按「租户＋环境＋可信主体＋操作＋原键」查证，不按 operation_id 猜测。
func (s *Store) OperationByKey(ctx context.Context, env, tenant, actor, kind,
	key string) (OperationView, error) {
	var out OperationView
	var entry, version, receipt, audit, trace, call, input sql.NullString
	err := s.db.QueryRowContext(ctx, selectOperationByKey, env, tenant, actor, kind, key).Scan(
		&out.OperationID, &out.Kind, &out.State, &entry, &version, &out.ActorRef,
		&out.IdempotencyKey, &out.RequestDigest, &receipt, &audit, &trace,
		&call, &input, &out.CreatedAt)
	out.EntryID, out.VersionID, out.AuditIntent = entry.String, version.String, audit.String
	out.TraceRef, out.ExternalCallID, out.ExternalInputDigest = trace.String, call.String, input.String
	if receipt.Valid {
		out.Receipt = []byte(receipt.String)
	}
	return out, storeFault(err)
}
