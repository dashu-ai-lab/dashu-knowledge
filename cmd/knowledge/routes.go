package main

import (
	"database/sql"
	"fmt"
	"net/http"
	"strings"

	"github.com/dashu-ai-lab/dashu-knowledge/internal/application"
	contextapp "github.com/dashu-ai-lab/dashu-knowledge/internal/application/context"
	"github.com/dashu-ai-lab/dashu-knowledge/internal/application/knowledge"
	"github.com/dashu-ai-lab/dashu-knowledge/internal/context-access"
	"github.com/dashu-ai-lab/dashu-knowledge/internal/infrastructure/authority"
	"github.com/dashu-ai-lab/dashu-knowledge/internal/infrastructure/contextstore"
	"github.com/dashu-ai-lab/dashu-knowledge/internal/infrastructure/identity"
	"github.com/dashu-ai-lab/dashu-knowledge/internal/infrastructure/ragflow"
	"github.com/dashu-ai-lab/dashu-knowledge/internal/knowledge-access"
	"github.com/dashu-ai-lab/dashu-knowledge/internal/platform/specconst"

	_ "github.com/jackc/pgx/v5/stdlib"
)

// 逐操作动作键与宿主目录一致；配置未提供动作即由入口失败关闭。
const (
	opRetrieve       = "retrieveAuthorizedKnowledge"
	opCitation       = "readAuthorizedCitation"
	opResolve        = "resolveContext"
	opGlossaryList   = "listGlossaryEntries"
	opGlossaryCreate = "createGlossaryEntry"
	opGlossaryGet    = "readGlossaryEntry"
	opGlossaryPatch  = "updateGlossaryEntry"
	opMemoryCreate   = "createMemoryEntry"
	opMemoryList     = "listMemoryEntries"
	opMemoryGet      = "readMemoryEntry"
	opMemoryCorrect  = "correctMemoryEntry"
	opMemoryInvalid  = "invalidateMemoryEntry"
	opMaterials      = "readTaskMaterials"
)

// 锁定的服务端检索配置快照：试点初值、待责任域签认；收费模型路线保持关闭。
const (
	lockedCandidateWindow = 20
	lockedThreshold       = 0.2
	lockedKeywordWeight   = 0.7
	lockedSemanticWeight  = 0.3
)

// allOperations 是生产装配必须逐项登记动作的 13 项操作键，与目录同序。
var allOperations = []string{
	opRetrieve, opCitation, opResolve, opGlossaryList, opGlossaryCreate,
	opGlossaryGet, opGlossaryPatch, opMemoryCreate, opMemoryList, opMemoryGet,
	opMemoryCorrect, opMemoryInvalid, opMaterials,
}

// Route 是宿主目录中的一项；按方法和路径去重，不含公开 /api/v2 路由。
type Route struct{ Method, Path string }

// ports 是组合根逐项注入的窄端口集合；两个装配分面共用同一组接口。
type ports struct {
	bindings  application.BindingAuthority
	permits   application.ResourceAuthority
	citations application.CitationProjection
	authority contextapp.Authority
	resolve   contextapp.ResolveAuthority
	materials contextaccess.MaterialFacts
}

// productionPorts 用可注入权威坐标构造真实适配器，不注入失败关闭桩。
func productionPorts(cfg Config) (ports, error) {
	p, err := authority.NewPorts(cfg.AuthorityBaseURL)
	if err != nil {
		return ports{}, err
	}
	return ports{bindings: p.Bindings, permits: p.Permits, citations: p.Citations,
		authority: p.Policy, resolve: p.Policy, materials: p.Materials}, nil
}

// isolatedPorts 是「权威未签认」的显式降级分面，只供隔离反例测试。
func isolatedPorts() ports {
	stub := authority.FailClosed{}
	return ports{bindings: stub, permits: stub, citations: stub,
		authority: stub, resolve: stub, materials: stub}
}

// assemblyPorts 按分面选择权威来源；未知分面拒绝装配、不隐式回落。
func assemblyPorts(cfg Config) (ports, error) {
	switch cfg.Mode {
	case modeProduction:
		return productionPorts(cfg)
	case modeIsolated:
		return isolatedPorts(), nil
	default:
		return ports{}, fmt.Errorf("%w: 装配分面未登记", specconst.Internal)
	}
}

// Catalog 是主分册 §2 定稿的 13 项宿主目录，按声明顺序登记。
var Catalog = []Route{
	{http.MethodPost, "/internal/v1/knowledge/retrievals"},
	{http.MethodGet, "/internal/v1/knowledge/citations/{citation_id}"},
	{http.MethodPost, "/internal/v1/contexts/resolve"},
	{http.MethodGet, "/internal/v1/glossary-entries"},
	{http.MethodPost, "/internal/v1/glossary-entries"},
	{http.MethodGet, "/internal/v1/glossary-entries/{entry_id}"},
	{http.MethodPatch, "/internal/v1/glossary-entries/{entry_id}"},
	{http.MethodPost, "/internal/v1/memory-entries"},
	{http.MethodGet, "/internal/v1/memory-entries"},
	{http.MethodGet, "/internal/v1/memory-entries/{entry_id}"},
	{http.MethodPost, "/internal/v1/memory-entries/{entry_id}/corrections"},
	{http.MethodPost, "/internal/v1/memory-entries/{entry_id}/invalidations"},
	{http.MethodGet, "/internal/v1/task-materials"},
}

// assemble 是唯一组合根：按分面注入权威适配器，候选路由按开关显式挂载。
func assemble(cfg Config) (*http.ServeMux, error) {
	p, err := assemblyPorts(cfg)
	if err != nil {
		return nil, err
	}
	id, err := identity.New(cfg.IdentityBaseURL, cfg.HostAudience)
	if err != nil {
		return nil, err
	}
	index, err := ragflow.New(cfg.RAGFlowBaseURL, ragflow.Config{
		CandidateWindow: lockedCandidateWindow, Threshold: lockedThreshold,
		KeywordWeight: lockedKeywordWeight, SemanticWeight: lockedSemanticWeight,
	})
	if err != nil {
		return nil, err
	}
	db, err := sql.Open("pgx", cfg.DatabaseDSN)
	if err != nil {
		return nil, fmt.Errorf("%w: 数据库连接池初始化失败", specconst.DatabaseDown)
	}
	store, err := contextstore.New(db)
	if err != nil {
		return nil, err
	}
	adapter, err := contextstore.NewAdapter(store)
	if err != nil {
		return nil, err
	}
	knowledgeSvc, err := knowledgeapp.New(p.bindings, p.permits, index, p.citations)
	if err != nil {
		return nil, err
	}
	bridge, err := contextapp.NewKnowledgeBridge(knowledgeSvc)
	if err != nil {
		return nil, err
	}
	contextSvc, err := contextapp.New(adapter, p.authority)
	if err != nil {
		return nil, err
	}
	resolveSvc, err := contextapp.NewResolve(contextSvc, p.resolve, bridge,
		authority.Enabled(cfg.EnableContextCandidates))
	if err != nil {
		return nil, err
	}
	mux := http.NewServeMux()
	(&knowledgeaccess.Service{Auth: id, Retrieval: knowledgeSvc,
		Citations: knowledgeSvc, Actions: cfg.Actions}).Mount(mux)
	candidates := &contextaccess.Service{Auth: id, App: contextSvc,
		Resolve: resolveSvc, Materials: p.materials, Actions: cfg.Actions}
	if cfg.EnableContextCandidates {
		candidates.MountContext(mux)
	}
	if cfg.EnableTaskMaterialsHandoff {
		candidates.MountMaterials(mux)
	}
	return mux, nil
}

// catalogErrors 核对 13 项无重复且全部限于私有 /internal/v1 前缀。
func catalogErrors() error {
	if len(Catalog) != 13 {
		return fmt.Errorf("%w: 宿主目录不是 13 项", specconst.Internal)
	}
	seen := map[string]bool{}
	for _, route := range Catalog {
		key := route.Method + " " + route.Path
		if seen[key] || !strings.HasPrefix(route.Path, "/internal/v1/") {
			return fmt.Errorf("%w: 宿主目录存在重复或非私有路由", specconst.Internal)
		}
		seen[key] = true
	}
	return nil
}
