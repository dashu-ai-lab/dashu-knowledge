package contextaccess

import (
	"net/http"
	"strings"

	contextdomain "github.com/dashu-ai-lab/dashu-knowledge/internal/domain/context"
	"github.com/dashu-ai-lab/dashu-knowledge/internal/platform"
	"github.com/dashu-ai-lab/dashu-knowledge/internal/platform/specconst"
)

// listGlossary 只返回当前、可见、有效词项，逐页验权由用例完成。
func (s *Service) listGlossary(w http.ResponseWriter, r *http.Request) error {
	scope, err := s.authenticate(r, opGlossaryList)
	if err != nil {
		return err
	}
	q, err := pageQuery(r)
	if err != nil {
		return err
	}
	out, err := s.App.ListGlossary(r.Context(), scope, q)
	if err != nil {
		return err
	}
	platform.WriteOK(w, out)
	return nil
}

// createGlossary 创建成功返回 201、详情 Location 与强 ETag。
func (s *Service) createGlossary(w http.ResponseWriter, r *http.Request) error {
	var in contextdomain.GlossaryCreate
	body, err := decode(r, &in)
	if err != nil {
		return err
	}
	scope, err := s.authenticate(r, opGlossaryCreate)
	if err != nil {
		return err
	}
	cmd, err := command(r, opGlossaryCreate, "", body, false, false)
	if err != nil {
		return err
	}
	cmd.ScopeKind, cmd.ApprovalRef = in.ScopeKind, in.ApprovalRef
	out, err := s.App.CreateGlossary(r.Context(), scope, cmd, in)
	if err != nil {
		return err
	}
	writeResult(w, out)
	return nil
}

// getGlossary 每次复核当前授权、版本与来源，不返回失效历史正文。
func (s *Service) getGlossary(w http.ResponseWriter, r *http.Request) error {
	scope, err := s.authenticate(r, opGlossaryGet)
	if err != nil {
		return err
	}
	id := r.PathValue("entry_id")
	if id == "" || strings.Contains(id, "/") {
		return specconst.Invalid
	}
	item, tag, err := s.App.GetGlossary(r.Context(), scope, id)
	if err != nil {
		return err
	}
	platform.WriteOKETag(w, platform.StrongETag(tag), item)
	return nil
}

// patchGlossary 内容修改与单独失效互斥，两支都须原键与强 If-Match。
func (s *Service) patchGlossary(w http.ResponseWriter, r *http.Request) error {
	var in contextdomain.GlossaryPatch
	body, err := decode(r, &in)
	if err != nil {
		return err
	}
	scope, err := s.authenticate(r, opGlossaryPatch)
	if err != nil {
		return err
	}
	id := r.PathValue("entry_id")
	cmd, err := command(r, opGlossaryPatch, id, body, true, false)
	if err != nil {
		return err
	}
	out, err := s.App.PatchGlossary(r.Context(), scope, id, cmd, in)
	if err != nil {
		return err
	}
	writeResult(w, out)
	return nil
}
