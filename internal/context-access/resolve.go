package contextaccess

import (
	"net/http"

	contextdomain "github.com/dashu-ai-lab/dashu-knowledge/internal/domain/context"
	"github.com/dashu-ai-lab/dashu-knowledge/internal/platform"
	"github.com/dashu-ai-lab/dashu-knowledge/internal/platform/specconst"
)

// resolve 是只读命令：不接受幂等键、If-Match 或任何写入头。
func (s *Service) resolve(w http.ResponseWriter, r *http.Request) error {
	if r.Header.Get(specconst.HeaderIdempotency) != "" ||
		r.Header.Get(specconst.HeaderIfMatch) != "" {
		return specconst.Invalid
	}
	var in contextdomain.ResolveInput
	if _, err := decode(r, &in); err != nil {
		return err
	}
	scope, err := s.authenticate(r, opResolve)
	if err != nil {
		return err
	}
	out, err := s.Resolve.Resolve(r.Context(), scope, in)
	if err != nil {
		return err
	}
	platform.WriteOK(w, out)
	return nil
}

// materials 只返回本域可证材料事实；依赖不可证显式报错，不投影为空页。
func (s *Service) materials(w http.ResponseWriter, r *http.Request) error {
	scope, err := s.authenticate(r, opMaterials)
	if err != nil {
		return err
	}
	if s.Materials == nil {
		return specconst.DependencyDown
	}
	facts, err := s.Materials.Facts(r.Context(), scope)
	if err != nil {
		return err
	}
	platform.WriteOK(w, facts)
	return nil
}
