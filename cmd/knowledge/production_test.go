package main

import (
	"errors"
	"testing"

	"github.com/dashu-ai-lab/dashu-knowledge/internal/infrastructure/authority"
	"github.com/dashu-ai-lab/dashu-knowledge/internal/platform"
	"github.com/dashu-ai-lab/dashu-knowledge/internal/platform/specconst"
)

// productionConfig 是可复用的完整生产配置基线，缺项由用例逐项注入。
func productionConfig() Config {
	cfg := testConfig()
	cfg.Mode = modeProduction
	cfg.LogLevel = defaultLogLevel
	cfg.AuthorityBaseURL = "https://authority.invalid"
	cfg.DatabaseRole = "knowledge_context_writer"
	cfg.Actions = allActions()
	return cfg
}

// TestProductionConfigValidation 核对强制校验与候选开关默认关闭。
func TestProductionConfigValidation(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*Config)
		valid  bool
	}{
		{"完整生产配置", func(*Config) {}, true},
		{"缺权威基址", func(c *Config) { c.AuthorityBaseURL = "" }, false},
		{"明文权威基址", func(c *Config) { c.AuthorityBaseURL = "http://authority.invalid" }, false},
		{"缺逐操作动作", func(c *Config) { delete(c.Actions, opMemoryCorrect) }, false},
		{"缺最小角色", func(c *Config) { c.DatabaseRole = "" }, false},
		{"演示角色", func(c *Config) { c.DatabaseRole = "demo-writer" }, false},
		{"共享写角色", func(c *Config) { c.DatabaseRole = "admin/super" }, false},
		{"未登记分面", func(c *Config) { c.Mode = "pilot" }, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			cfg := productionConfig()
			c.mutate(&cfg)
			if (cfg.Validate() == nil) != c.valid {
				t.Fatalf("Validate()=%v 期望合法=%v", cfg.Validate(), c.valid)
			}
			if cfg.EnableContextCandidates || cfg.EnableTaskMaterialsHandoff {
				t.Fatal("装配校验不得自动开启候选开关")
			}
		})
	}
}

// TestAssemblyFacets 断言 production 不注入失败关闭桩，隔离分面仍全量失败关闭。
func TestAssemblyFacets(t *testing.T) {
	isolated, err := assemblyPorts(Config{Mode: modeIsolated})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := isolated.bindings.(authority.FailClosed); !ok {
		t.Fatal("隔离分面应保留失败关闭桩")
	}
	production, err := assemblyPorts(productionConfig())
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := production.bindings.(authority.FailClosed); ok {
		t.Fatal("生产装配不得注入失败关闭桩")
	}
	if _, ok := production.bindings.(*authority.Bindings); !ok {
		t.Fatal("生产装配应注入真实绑定适配器")
	}
	_, err = assemblyPorts(Config{Mode: "pilot"})
	if !errors.Is(err, specconst.Internal) {
		t.Fatalf("未知分面未按已登记码拒绝: %v", err)
	}
}

// TestProductionAssembleKeepsGateState 装配可用只证明可装配，不改变门禁台账。
func TestProductionAssembleKeepsGateState(t *testing.T) {
	mux, err := assemble(productionConfig())
	if err != nil || mux == nil {
		t.Fatalf("生产装配失败: %v", err)
	}
	for id, status := range platform.Gates() {
		if status != platform.GatePending || id == "" {
			t.Fatalf("装配校验提级了门禁: %s=%s", id, status)
		}
	}
	if len(platform.CandidateRoutes()) != 0 {
		t.Fatal("装配校验不应注册候选专属路由")
	}
	if err = catalogErrors(); err != nil {
		t.Fatal(err)
	}
}

// TestCheckConfigEntry 核对只校验不监听的可复验入口与错误码描述。
func TestCheckConfigEntry(t *testing.T) {
	t.Setenv(envAudience, "")
	t.Setenv(envMode, modeIsolated)
	t.Setenv(envActions, opRetrieve+"=knowledge.retrieve")
	t.Setenv(envIdentity, "https://identity.invalid")
	t.Setenv(envRAGFlow, "https://ragflow.invalid")
	t.Setenv(envDSN, "host=db.invalid dbname=knowledge")
	if got := checkConfig(); got != 1 {
		t.Fatalf("缺受众应拒绝启动, 退出码=%d", got)
	}
	t.Setenv(envAudience, "dashu-knowledge-host")
	if got := checkConfig(); got != 0 {
		t.Fatalf("合法配置应通过校验, 退出码=%d", got)
	}
}
