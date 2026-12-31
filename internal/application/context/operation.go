package contextapp

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"

	"github.com/dashu-ai-lab/dashu-knowledge/internal/domain/context"
	"github.com/dashu-ai-lab/dashu-knowledge/internal/platform"
	"github.com/dashu-ai-lab/dashu-knowledge/internal/platform/specconst"
)

// 持久命令状态与类别集中声明，避免散落字符串充当业务事实。
const (
	statePending      = "PENDING"
	stateConfirmed    = "CONFIRMED"
	stateReconciling  = "RECONCILING"
	opGlossaryCreate  = "GLOSSARY_CREATE"
	opGlossaryUpdate  = "GLOSSARY_UPDATE"
	opGlossaryInvalid = "GLOSSARY_INVALIDATE"
	opMemoryCreate    = "MEMORY_CREATE"
	opMemoryCorrect   = "MEMORY_CORRECTION"
	opMemoryInvalid   = "MEMORY_INVALIDATION"
)

// Service 组合事务仓储与在线权威端口，任何缺省都必须显式拒绝构造。
type Service struct {
	Store     Store
	Authority Authority
}

// New 要求两个端口齐备，避免部分装配产生绕过权威的写路径。
func New(store Store, authority Authority) (*Service, error) {
	if store == nil || authority == nil {
		return nil, fmt.Errorf("%w: 上下文用例需要事务仓储与在线权威端口", specconst.Internal)
	}
	return &Service{Store: store, Authority: authority}, nil
}

// DigestOf 计算规范化请求摘要，只用于同键异参判定，不保存请求正文。
func DigestOf(body []byte) string {
	sum := sha256.Sum256(body)
	return specconst.DigestPrefix + hex.EncodeToString(sum[:])
}

// operationID 由原键与摘要派生稳定坐标；不换键重发，不引入随机值。
func operationID(cmd Command) string {
	sum := sha256.Sum256([]byte(cmd.Key + ":" + cmd.Digest))
	return "op-" + hex.EncodeToString(sum[:])[:specconst.DigestHexLen]
}

// outcome 是一次条件写的回执、条件头与审计意图，全部同事务落库。
type outcome struct {
	Receipt  []byte
	ETag     string
	Location string
	Audit    string
	EntryID  string
	Created  bool
}

// commit 固定写顺序：当前权限 → 原键与原摘要查证 → 首次写比较强标签 → 批准 → 原子写。
func (s *Service) commit(ctx context.Context, scope Scope, cmd Command,
	fn func(Unit) (outcome, error)) (Result, error) {
	if err := s.Authority.Verify(ctx, scope, cmd.Op); err != nil {
		return Result{}, err
	}
	op, err := s.Store.OperationByKey(ctx, scope, cmd.Op, cmd.Key)
	if err == nil {
		return replay(op, cmd)
	}
	if !errors.Is(err, ErrNoOperation) {
		return Result{}, err
	}
	if err = s.checkCondition(ctx, scope, cmd); err != nil {
		return Result{}, err
	}
	if !cmd.SkipApproval && contextdomain.ScopeNeedsApproval(cmd.ScopeKind) {
		if err = s.Authority.ConsumeApproval(ctx, scope, cmd.ApprovalRef, cmd.Digest); err != nil {
			return Result{}, err
		}
	}
	var out outcome
	if err = s.Store.Within(ctx, func(u Unit) error {
		var writeErr error
		if out, writeErr = fn(u); writeErr != nil {
			return writeErr
		}
		if writeErr = u.PutOperation(ctx, scope, Operation{
			OperationID: operationID(cmd), Kind: cmd.Op, State: statePending,
			EntryID: out.EntryID, VersionID: out.ETag, Actor: scope.Actor,
			IdempotencyKey: cmd.Key, RequestDigest: cmd.Digest,
		}); writeErr != nil {
			return writeErr
		}
		return u.ConfirmOperation(ctx, scope, operationID(cmd), out.Receipt, out.Audit)
	}); err != nil {
		platform.LogStep(ctx, "context_commit", cmd.Op, err)
		return Result{}, err
	}
	platform.LogStep(ctx, "context_commit", cmd.Op, nil)
	return Result{Receipt: out.Receipt, ETag: out.ETag, EntryID: out.EntryID,
		Location: out.Location, Created: out.Created}, nil
}

// replay 同键同参恢复原回执；已推进版本不再比较强标签，未决不冒充成功。
func replay(op Operation, cmd Command) (Result, error) {
	if op.RequestDigest != cmd.Digest {
		return Result{}, specconst.KeyMismatch
	}
	if op.State != stateConfirmed || len(op.Receipt) == 0 {
		return Result{}, specconst.ConflictState
	}
	return Result{Receipt: op.Receipt, ETag: op.VersionID, EntryID: op.EntryID,
		Location: locationFor(cmd.Op, op.EntryID)}, nil
}

// checkCondition 只对首次条件写比较当前强标签；缺头与格式错误分开报错。
func (s *Service) checkCondition(ctx context.Context, scope Scope, cmd Command) error {
	if !cmd.NeedsIfMatch {
		return nil
	}
	tag, err := contextdomain.StrongTag(cmd.IfMatch)
	if err != nil {
		return err
	}
	current, err := currentVersion(s.Store, ctx, scope, cmd)
	if err != nil {
		return specconst.NotFound
	}
	if current != tag {
		return specconst.Precondition
	}
	return nil
}

// currentVersion 按命令类别读取当前版本标签，只用于首次条件写的比对。
func currentVersion(store Store, ctx context.Context, scope Scope, cmd Command) (string, error) {
	if cmd.Memory {
		item, err := store.CurrentMemory(ctx, scope, cmd.EntryID)
		return item.VersionID, err
	}
	item, err := store.CurrentGlossary(ctx, scope, cmd.EntryID)
	return item.VersionID, err
}

// ErrNoOperation 表示原键下没有已登记命令，由仓储按本哨兵返回，文本自带错误码与描述。
var ErrNoOperation = fmt.Errorf("%w: 原键下无已登记命令", specconst.NotFound)

// hideForbidden 把撤权与不可见统一为 404001，不透露隐藏对象存在性。
func hideForbidden(err error) error {
	if err == specconst.Forbidden || err == specconst.NotFound {
		return specconst.NotFound
	}
	return err
}

// locationFor 把回执定位到同一宿主的权威详情路径。
func locationFor(op, entry string) string {
	switch op {
	case opGlossaryCreate, opGlossaryUpdate, opGlossaryInvalid:
		return "/internal/v1/glossary-entries/" + entry
	default:
		return "/internal/v1/memory-entries/" + entry
	}
}
