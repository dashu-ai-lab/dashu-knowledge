package main

import (
	"net/http"
	"testing"
)

// TestCatalogMatchesOperations 核对 13 项目录、操作键与动作登记一一对应。
func TestCatalogMatchesOperations(t *testing.T) {
	if err := catalogErrors(); err != nil {
		t.Fatal(err)
	}
	if len(Catalog) != len(allOperations) || len(Catalog) != 13 {
		t.Fatalf("目录与操作键数量不符: %d/%d", len(Catalog), len(allOperations))
	}
	seen := map[string]bool{}
	for _, op := range allOperations {
		if seen[op] || op == "" {
			t.Fatalf("操作键重复或为空: %s", op)
		}
		seen[op] = true
	}
	for op := range allActions() {
		if !seen[op] {
			t.Fatalf("动作映射含目录外操作: %s", op)
		}
	}
}

// TestFacetRouteRegistration 核对两个装配分面的候选开关隔离与目录去重。
func TestFacetRouteRegistration(t *testing.T) {
	cases := []struct {
		name           string
		enableContext  bool
		enableHandoff  bool
		wantRegistered int
	}{
		{"隔离分面缺省", false, false, 2},
		{"生产分面缺省", false, false, 2},
		{"显式开启全部候选", true, true, 13},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			cfg := productionConfig()
			if c.name == "隔离分面缺省" {
				cfg = testConfig()
			}
			cfg.EnableContextCandidates, cfg.EnableTaskMaterialsHandoff = c.enableContext, c.enableHandoff
			mux, err := assemble(cfg)
			if err != nil {
				t.Fatal(err)
			}
			got := 0
			for _, route := range Catalog {
				if registered(mux, route) != "" {
					got++
				}
			}
			if got != c.wantRegistered {
				t.Fatalf("可达路由数=%d 期望=%d", got, c.wantRegistered)
			}
			for _, path := range []string{"/api/v2/task-materials", "/internal/v1/diagnostic-links"} {
				if registered(mux, Route{Method: http.MethodGet, Path: path}) != "" {
					t.Fatalf("注册了目录外路由 %s", path)
				}
			}
		})
	}
}
