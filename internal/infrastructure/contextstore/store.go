// Package contextstore 以 database/sql 与 pgx/v5/stdlib 适配上下文域三张表。
// 作用域唯一性、当前版本、摘要格式与回执约束由 schema.sql 的 SQL 兜底，本包不复制业务裁决。
package contextstore

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/dashu-ai-lab/dashu-knowledge/internal/platform/specconst"

	_ "github.com/jackc/pgx/v5/stdlib"
)

// 仓储不擅自执行 DDL 或回填；启动与测试都只面对已由 DBA 建立的隔离空库。
const pgxDriver = "pgx"

// Store 只持有连接池，事务边界由应用用例通过 Within 划定。
type Store struct{ db *sql.DB }

// New 要求连接池由组合根注入，避免仓储自行读取 DSN 或凭据。
func New(db *sql.DB) (*Store, error) {
	if db == nil {
		return nil, fmt.Errorf("%w: 上下文仓储需要注入数据库连接池", specconst.Internal)
	}
	return &Store{db: db}, nil
}

// Unit 是单个事务内的窄工作单元，不把 *sql.Tx 暴露到应用或领域层。
type Unit struct{ tx *sql.Tx }

// Within 开启、提交或回滚事务；用例在回调内决定条件写与命令状态迁移。
func (s *Store) Within(ctx context.Context, fn func(*Unit) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return storeFault(err)
	}
	if err = fn(&Unit{tx: tx}); err != nil {
		_ = tx.Rollback()
		return withFault(err, specconst.DatabaseDown)
	}
	return storeFault(tx.Commit())
}

// Ping 供组合根确认隔离库可达，不触碰表结构与数据。
func (s *Store) Ping(ctx context.Context) error { return storeFault(s.db.PingContext(ctx)) }

// exec 把事务内执行收敛到一处，保持调用点只声明 SQL 与参数。
func (u *Unit) exec(ctx context.Context, query string, args ...any) error {
	_, err := u.tx.ExecContext(ctx, query, args...)
	return storeFault(err)
}

// StoreReader 提供只读查询能力，全部语句仍由本包持有。
func (s *Store) query(ctx context.Context, query string, args ...any) (*sql.Rows, error) {
	rows, err := s.db.QueryContext(ctx, query, args...)
	return rows, storeFault(err)
}

// storeFault 把驱动与标准库错误收敛为登记错误码；无行哨兵由适配层立即转码。
// 已带码的错误原样透传，不外传 SQL 原文、DSN 或上游异常栈。
func storeFault(err error) error {
	if err == nil || errors.Is(err, sql.ErrNoRows) {
		return err
	}
	var f specconst.Fault
	if errors.As(err, &f) {
		return err
	}
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
		return specconst.UpstreamTimeout
	}
	return specconst.DatabaseDown
}

// withFault 保留用例原因链并附加登记错误码，避免内部过程上抛无码异常。
func withFault(err error, fallback specconst.Fault) error {
	if err == nil {
		return nil
	}
	var f specconst.Fault
	if errors.As(err, &f) {
		return err
	}
	return fmt.Errorf("%w: %w", fallback, err)
}
