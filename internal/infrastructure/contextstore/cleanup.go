package contextstore

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/dashu-ai-lab/dashu-knowledge/internal/platform/specconst"
)

// 清理查询以失效/过期/创建时间为前导条件，命中 schema.sql 已有的前导索引。
// 不建专用失效队列表、反向清单索引，也不把隔离空库计划宣称生产同条件复测。
const (
	cleanupInvalidatedGlossary = `SELECT entry_id, version_id FROM knowledge.glossary_version
		WHERE invalidated_at IS NOT NULL AND invalidated_at < $1
		ORDER BY invalidated_at, environment_ref, tenant_id, entry_id LIMIT $2`
	cleanupInvalidatedMemory = `SELECT entry_id, version_id FROM knowledge.memory_version
		WHERE invalidated_at IS NOT NULL AND invalidated_at < $1
		ORDER BY invalidated_at, environment_ref, tenant_id, entry_id LIMIT $2`
	cleanupExpiredMemory = `SELECT entry_id, version_id FROM knowledge.memory_version
		WHERE state = 'ACTIVE' AND expires_at < $1
		ORDER BY expires_at, environment_ref, tenant_id, entry_id LIMIT $2`
	cleanupOldOperations = `SELECT operation_id FROM knowledge.context_operation
		WHERE state IN ('CONFIRMED', 'REJECTED') AND created_at < $1
		ORDER BY created_at, environment_ref, tenant_id, operation_id LIMIT $2`
)

// CleanupQuery 登记查询名、正文与期望的前导索引，便于代表性 EXPLAIN 复核。
type CleanupQuery struct{ Name, SQL, LeadingIndex string }

// CleanupQueries 是全部清理前导索引对应查询，数量与 schema.sql 的前导索引一致。
var CleanupQueries = []CleanupQuery{
	{"失效词库", cleanupInvalidatedGlossary, "idx_glossary_version_invalidated"},
	{"失效记忆", cleanupInvalidatedMemory, "idx_memory_version_invalidated"},
	{"过期记忆", cleanupExpiredMemory, "idx_memory_version_expiry"},
	{"保留窗口命令", cleanupOldOperations, "idx_context_operation_retention"},
}

// Explain 返回代表性查询在隔离空库上的执行计划文本，不执行删除或回填。
func (s *Store) Explain(ctx context.Context, q CleanupQuery) (string, error) {
	if q.SQL == "" || q.LeadingIndex == "" {
		return "", fmt.Errorf("%w: 清理查询未登记完整", specconst.Internal)
	}
	rows, err := s.db.QueryContext(ctx, "EXPLAIN (COSTS OFF) "+q.SQL,
		time.Now().UTC().Add(-time.Hour), defaultCleanupBatch)
	if err != nil {
		return "", storeFault(err)
	}
	defer rows.Close()
	lines := []string{}
	for rows.Next() {
		var line string
		if err = rows.Scan(&line); err != nil {
			return "", storeFault(err)
		}
		lines = append(lines, line)
	}
	return strings.Join(lines, "\n"), storeFault(rows.Err())
}

// defaultCleanupBatch 只是代表性计划的采样上限，不是生产保留窗口阈值。
const defaultCleanupBatch = 50
