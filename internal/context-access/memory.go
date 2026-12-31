package contextaccess

import (
	"net/http"

	contextdomain "github.com/dashu-ai-lab/dashu-knowledge/internal/domain/context"
	"github.com/dashu-ai-lab/dashu-knowledge/internal/platform"
)

// createMemory 恰一内容与来源规则由领域校验，外部引用须有可证来源。
func (s *Service) createMemory(w http.ResponseWriter, r *http.Request) error {
	var in contextdomain.MemoryCreate
	body, err := decode(r, &in)
	if err != nil {
		return err
	}
	scope, err := s.authenticate(r, opMemoryCreate)
	if err != nil {
		return err
	}
	cmd, err := command(r, opMemoryCreate, "", body, false, true)
	if err != nil {
		return err
	}
	cmd.ScopeKind, cmd.ApprovalRef = in.ScopeKind, in.ApprovalRef
	out, err := s.App.CreateMemory(r.Context(), scope, cmd, in)
	if err != nil {
		return err
	}
	writeResult(w, out)
	return nil
}

// listMemory 只返回当前、可见、有效版本。
func (s *Service) listMemory(w http.ResponseWriter, r *http.Request) error {
	scope, err := s.authenticate(r, opMemoryList)
	if err != nil {
		return err
	}
	q, err := pageQuery(r)
	if err != nil {
		return err
	}
	out, err := s.App.ListMemory(r.Context(), scope, q)
	if err != nil {
		return err
	}
	platform.WriteOK(w, out)
	return nil
}

// getMemory 每次复核当前权限、版本与内容许可。
func (s *Service) getMemory(w http.ResponseWriter, r *http.Request) error {
	scope, err := s.authenticate(r, opMemoryGet)
	if err != nil {
		return err
	}
	item, tag, err := s.App.GetMemory(r.Context(), scope, r.PathValue("entry_id"))
	if err != nil {
		return err
	}
	platform.WriteOKETag(w, platform.StrongETag(tag), item)
	return nil
}

// correctMemory 以强 If-Match 生成新版本，沿用原范围、期限与置信度。
func (s *Service) correctMemory(w http.ResponseWriter, r *http.Request) error {
	var in contextdomain.MemoryCorrection
	body, err := decode(r, &in)
	if err != nil {
		return err
	}
	scope, err := s.authenticate(r, opMemoryCorrect)
	if err != nil {
		return err
	}
	id := r.PathValue("entry_id")
	cmd, err := command(r, opMemoryCorrect, id, body, true, true)
	if err != nil {
		return err
	}
	out, err := s.App.CorrectMemory(r.Context(), scope, id, cmd, in)
	if err != nil {
		return err
	}
	writeResult(w, out)
	return nil
}

// invalidateMemory 普通 BFF 支须强条件；源事件坐标由入口显式拒绝。
func (s *Service) invalidateMemory(w http.ResponseWriter, r *http.Request) error {
	var in contextdomain.MemoryInvalidation
	body, err := decode(r, &in)
	if err != nil {
		return err
	}
	scope, err := s.authenticate(r, opMemoryInvalid)
	if err != nil {
		return err
	}
	id := r.PathValue("entry_id")
	cmd, err := command(r, opMemoryInvalid, id, body, true, true)
	if err != nil {
		return err
	}
	out, err := s.App.InvalidateMemory(r.Context(), scope, id, cmd, in)
	if err != nil {
		return err
	}
	writeResult(w, out)
	return nil
}
