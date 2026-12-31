package main

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/dashu-ai-lab/dashu-knowledge/internal/platform/specconst"
)

func testConfig() Config {
	return Config{Mode: modeIsolated, HostAudience: "dashu-knowledge-host",
		IdentityBaseURL: "https://identity.invalid", RAGFlowBaseURL: "https://ragflow.invalid",
		DatabaseDSN: "host=localhost dbname=knowledge_test", ListenAddress: "127.0.0.1:8080",
		UpstreamTimeout: upstreamTimeout,
		Actions:         map[string]string{opRetrieve: "knowledge.retrieve", opCitation: "knowledge.citation.read"}}
}

func allActions() map[string]string {
	return map[string]string{
		opRetrieve: "knowledge.retrieve", opCitation: "knowledge.citation.read",
		opResolve: "context.resolve", opGlossaryList: "context.glossary.list",
		opGlossaryCreate: "context.glossary.create", opGlossaryGet: "context.glossary.read",
		opGlossaryPatch: "context.glossary.update", opMemoryCreate: "context.memory.create",
		opMemoryList: "context.memory.list", opMemoryGet: "context.memory.read",
		opMemoryCorrect: "context.memory.correct", opMemoryInvalid: "context.memory.invalidate",
		opMaterials: "context.materials.read",
	}
}

// registered 返回该 (method, path) 在 mux 上的匹配模式，未注册为空串。
func registered(m *http.ServeMux, route Route) string {
	r := httptest.NewRequest(route.Method, route.Path, nil)
	r.Header.Set(specconst.HeaderRequestID, "test-route")
	_, pattern := m.Handler(r)
	return pattern
}

// TestDefaultMountOnlyTwoRoutes 缺省开关下仅两项迁移操作常开。
func TestDefaultMountOnlyTwoRoutes(t *testing.T) {
	cfg := testConfig()
	if cfg.EnableContextCandidates || cfg.EnableTaskMaterialsHandoff {
		t.Fatal("候选开关缺省必须为 false")
	}
	mux, err := assemble(cfg)
	if err != nil {
		t.Fatal(err)
	}
	for i, route := range Catalog {
		got := registered(mux, route)
		if i < 2 && got == "" || i >= 2 && got != "" {
			t.Fatalf("默认注册不符 %s %s -> %q", route.Method, route.Path, got)
		}
	}
}

// TestEnabledMountAllThirteenRoutes 显式开启后 13 项全部可达且无重复。
func TestEnabledMountAllThirteenRoutes(t *testing.T) {
	if err := catalogErrors(); err != nil {
		t.Fatal(err)
	}
	cfg := testConfig()
	cfg.EnableContextCandidates, cfg.EnableTaskMaterialsHandoff = true, true
	cfg.Actions = allActions()
	mux, err := assemble(cfg)
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, route := range Catalog {
		pattern := registered(mux, route)
		want := route.Method + " " + route.Path
		if pattern != want || seen[pattern] {
			t.Fatalf("目录项不可达或重复: %s -> %q", want, pattern)
		}
		seen[pattern] = true
	}
}

// TestNoPublicOrSeparateListener 无公开 /api/v2 路由，也无模块独立监听。
func TestNoPublicOrSeparateListener(t *testing.T) {
	cfg := testConfig()
	cfg.EnableContextCandidates, cfg.EnableTaskMaterialsHandoff = true, true
	mux, err := assemble(cfg)
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/api/v2/task-materials", "/api/v2/knowledge/retrievals",
		"/internal/v1/diagnostic-links"} {
		if got := registered(mux, Route{Method: http.MethodGet, Path: path}); got != "" {
			t.Fatalf("注册了目录外路由 %s -> %q", path, got)
		}
	}
	if err = catalogErrors(); err != nil {
		t.Fatal(err)
	}
}
