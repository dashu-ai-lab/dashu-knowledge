package main

import (
	"fmt"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/dashu-ai-lab/dashu-knowledge/internal/platform/specconst"
)

// Config 是组合根唯一的配置来源：受众、动作、外部基址与候选开关均显式注入。
// 缺省值只允许表达「不启用」，绝不回退演示凭据、旧受众或硬编码动作。
type Config struct {
	Mode                       string
	HostAudience               string
	Actions                    map[string]string
	IdentityBaseURL            string
	RAGFlowBaseURL             string
	AuthorityBaseURL           string
	DatabaseDSN                string
	DatabaseRole               string
	ListenAddress              string
	LogLevel                   string
	UpstreamTimeout            time.Duration
	EnableContextCandidates    bool
	EnableTaskMaterialsHandoff bool
}

// 环境变量名集中声明，避免字符串散落；开关缺省即 false。
const (
	envAudience          = "KNOWLEDGE_HOST_AUDIENCE"
	envActions           = "KNOWLEDGE_ACTION_MAP"
	envIdentity          = "KNOWLEDGE_IDENTITY_BASE_URL"
	envRAGFlow           = "KNOWLEDGE_RAGFLOW_BASE_URL"
	envAuthority         = "KNOWLEDGE_AUTHORITY_BASE_URL"
	envDSN               = "KNOWLEDGE_DATABASE_DSN"
	envDatabaseRole      = "KNOWLEDGE_DATABASE_ROLE"
	envListen            = "KNOWLEDGE_LISTEN_ADDRESS"
	envLogLevel          = "KNOWLEDGE_LOG_LEVEL"
	envMode              = "KNOWLEDGE_ASSEMBLY_MODE"
	envCandidates        = "KNOWLEDGE_ENABLE_CONTEXT_CANDIDATES"
	envHandoff           = "KNOWLEDGE_ENABLE_TASK_MATERIALS"
	defaultListenAddress = "127.0.0.1:8080"
	defaultLogLevel      = "INFO"
	modeProduction       = "production"
	modeIsolated         = "isolated"
	actionMapSeparator   = ","
	actionPairSeparator  = "="
	upstreamTimeout      = 3 * time.Second
)

// Load 从环境读取配置；动作映射按「操作=动作」逐项解析，不推断默认值。
func Load() Config {
	return Config{
		Mode:         envOr(envMode, modeIsolated),
		HostAudience: os.Getenv(envAudience), Actions: parseActions(os.Getenv(envActions)),
		IdentityBaseURL: os.Getenv(envIdentity), RAGFlowBaseURL: os.Getenv(envRAGFlow),
		AuthorityBaseURL: os.Getenv(envAuthority), DatabaseDSN: os.Getenv(envDSN),
		DatabaseRole:  os.Getenv(envDatabaseRole),
		ListenAddress: envOr(envListen, defaultListenAddress),
		LogLevel:      envOr(envLogLevel, defaultLogLevel), UpstreamTimeout: upstreamTimeout,
		EnableContextCandidates:    os.Getenv(envCandidates) == "true",
		EnableTaskMaterialsHandoff: os.Getenv(envHandoff) == "true",
	}
}

// parseActions 只接受成对且非空的登记项；格式不合法时保留空值供 Validate 拒绝。
func parseActions(raw string) map[string]string {
	out := map[string]string{}
	if raw == "" {
		return out
	}
	for _, item := range strings.Split(raw, actionMapSeparator) {
		parts := strings.Split(strings.TrimSpace(item), actionPairSeparator)
		if len(parts) == 2 && parts[0] != "" && parts[1] != "" {
			out[strings.TrimSpace(parts[0])] = strings.TrimSpace(parts[1])
		}
	}
	return out
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

// allowedLogLevels 与 platform 的 slog 等级一一对应，非法值拒绝启动。
var allowedLogLevels = map[string]bool{"DEBUG": true, "INFO": true, "WARN": true, "ERROR": true}

// Validate 对必要配置逐项强校验，缺失即拒绝启动，不产生演示装配。
func (c Config) Validate() error {
	if !allowedLogLevels[c.LogLevel] {
		return fmt.Errorf("%w: 日志等级未登记", specconst.Invalid)
	}
	if c.Mode != modeIsolated && c.Mode != modeProduction {
		return fmt.Errorf("%w: 装配分面未登记", specconst.Invalid)
	}
	if c.HostAudience == "" {
		return fmt.Errorf("%w: 宿主受众未登记", specconst.Invalid)
	}
	if len(c.Actions) == 0 {
		return fmt.Errorf("%w: 逐操作动作映射为空", specconst.Invalid)
	}
	for _, base := range []string{c.IdentityBaseURL, c.RAGFlowBaseURL} {
		if err := validateBaseURL(base); err != nil {
			return err
		}
	}
	if err := validateDSN(c.DatabaseDSN); err != nil {
		return err
	}
	if c.ListenAddress == "" || c.UpstreamTimeout <= 0 ||
		c.UpstreamTimeout >= specconst.RequestDeadline {
		return fmt.Errorf("%w: 监听地址或上游时限不合法", specconst.Invalid)
	}
	if c.Mode == modeProduction {
		return c.validateProduction()
	}
	return nil
}

// validateProduction 强制权威坐标、13 项动作与最小角色围栏齐备，缺项拒绝启动。
// 装配可用只证明配置完整，不放宽候选开关或门禁台账。
func (c Config) validateProduction() error {
	if err := validateBaseURL(c.AuthorityBaseURL); err != nil {
		return fmt.Errorf("%w: 权威基址未登记", specconst.Invalid)
	}
	for _, op := range allOperations {
		if c.Actions[op] == "" {
			return fmt.Errorf("%w: 生产装配缺少逐操作动作", specconst.Invalid)
		}
	}
	if err := validateRole(c.DatabaseRole); err != nil {
		return err
	}
	return nil
}

// validateRole 只接受具名最小角色，不接受演示值或共享写账号占位。
func validateRole(role string) error {
	if role == "" || strings.ContainsAny(role, " /;=") ||
		strings.Contains(role, "demo") || strings.Contains(role, "example") {
		return fmt.Errorf("%w: 数据库最小角色未登记", specconst.Invalid)
	}
	return nil
}

// validateBaseURL 只允许绝对 https URL，避免明文外部调用与协议回退。
func validateBaseURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.RawQuery != "" {
		return fmt.Errorf("%w: 外部基址不是有效 https 地址", specconst.Invalid)
	}
	return nil
}

// validateDSN 接受 URL 或键值对形式，但不允许空串与明文口令占位。
func validateDSN(raw string) error {
	if raw == "" || strings.Contains(raw, "demo") || strings.Contains(raw, "example") {
		return fmt.Errorf("%w: 数据库 DSN 未登记或含演示值", specconst.Invalid)
	}
	if strings.HasPrefix(raw, "postgres://") || strings.HasPrefix(raw, "postgresql://") {
		if _, err := url.Parse(raw); err != nil {
			return fmt.Errorf("%w: 数据库 DSN 格式不合法", specconst.Invalid)
		}
		return nil
	}
	if !strings.Contains(raw, "host=") {
		return fmt.Errorf("%w: 数据库 DSN 缺少可信主机", specconst.Invalid)
	}
	return nil
}
