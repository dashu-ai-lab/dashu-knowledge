package main

import (
	"testing"
	"time"
)

// baseConfig 是可复用的合法基线，测试用例只改动被验证的那一项。
func baseConfig() Config {
	return Config{
		Mode:            modeIsolated,
		HostAudience:    "dashu-knowledge-host",
		Actions:         map[string]string{"retrieveAuthorizedKnowledge": "knowledge.retrieve"},
		IdentityBaseURL: "https://identity.example.invalid",
		RAGFlowBaseURL:  "https://ragflow.example.invalid",
		DatabaseDSN:     "host=db.invalid dbname=knowledge",
		ListenAddress:   defaultListenAddress,
		LogLevel:        defaultLogLevel,
		UpstreamTimeout: upstreamTimeout,
	}
}

func TestConfigValidate(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*Config)
		valid  bool
	}{
		{"合法基线", func(*Config) {}, true},
		{"缺受众", func(c *Config) { c.HostAudience = "" }, false},
		{"空动作", func(c *Config) { c.Actions = nil }, false},
		{"非法动作映射", func(c *Config) { c.Actions = parseActions("bad-entry") }, false},
		{"缺 Identity 基址", func(c *Config) { c.IdentityBaseURL = "" }, false},
		{"明文基址", func(c *Config) { c.RAGFlowBaseURL = "http://ragflow.invalid" }, false},
		{"非法 DSN", func(c *Config) { c.DatabaseDSN = "host=demo.invalid" }, false},
		{"缺 DSN", func(c *Config) { c.DatabaseDSN = "" }, false},
		{"上游时限超入口截止", func(c *Config) { c.UpstreamTimeout = 20 * time.Second }, false},
		{"非法日志等级", func(c *Config) { c.LogLevel = "TRACE" }, false},
		{"DEBUG 日志等级", func(c *Config) { c.LogLevel = "DEBUG" }, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			cfg := baseConfig()
			c.mutate(&cfg)
			if (cfg.Validate() == nil) != c.valid {
				t.Fatalf("Validate()=%v 期望合法=%v", cfg.Validate(), c.valid)
			}
		})
	}
}

func TestCandidateSwitchesDefaultClosed(t *testing.T) {
	t.Setenv(envAudience, "")
	t.Setenv(envCandidates, "")
	t.Setenv(envHandoff, "")
	cfg := Load()
	if cfg.EnableContextCandidates || cfg.EnableTaskMaterialsHandoff {
		t.Fatal("候选开关默认必须关闭")
	}
	if cfg.UpstreamTimeout <= 0 || cfg.ListenAddress == "" {
		t.Fatal("缺省值不得为演示凭据或空装配")
	}
}

// TestLogLevelDefaultInfo 核对日志等级缺省为 INFO，不静默开启诊断级别。
func TestLogLevelDefaultInfo(t *testing.T) {
	t.Setenv(envLogLevel, "")
	if cfg := Load(); cfg.LogLevel != defaultLogLevel {
		t.Fatalf("日志等级缺省=%s 期望=%s", cfg.LogLevel, defaultLogLevel)
	}
}
