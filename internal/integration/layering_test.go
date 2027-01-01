package integration

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dashu-ai-lab/dashu-knowledge/internal/infrastructure/authority"
	"github.com/dashu-ai-lab/dashu-knowledge/internal/platform"
)

// repoRoot 是相对本包的仓库根，静态断言只读源码、不改正式文档。
const repoRoot = "../.."

// layerRules 与质量脚本的 LAYER_RULES 同口径，只登记禁用依赖与演示装配。
var layerRules = []struct {
	prefix   string
	patterns []string
}{
	{"internal/domain/", []string{"net/http", "database/sql", "pgx", "internal/infrastructure"}},
	{"internal/application/", []string{"internal/infrastructure", "internal/context-access"}},
	{"internal/knowledge-access/", []string{"database/sql", "pgx", "internal/infrastructure"}},
	{"internal/context-access/", []string{"database/sql", "pgx", "INSERT INTO knowledge"}},
	{"cmd/knowledge/", []string{"gomonkey", "mockToken", "example.com", "/api/v2"}},
}

// redlineIssues 对单个源码文件返回命中的红线，测试文件不参与生产装配断言。
func redlineIssues(rel, text string) []string {
	if strings.HasSuffix(rel, "_test.go") {
		return nil
	}
	// 与质量脚本同口径：注释中的禁用词说明不算真实依赖或装配。
	code := []string{}
	for _, line := range strings.Split(text, "\n") {
		if !strings.HasPrefix(strings.TrimSpace(line), "//") {
			code = append(code, line)
		}
	}
	out := []string{}
	for _, rule := range layerRules {
		if !strings.HasPrefix(rel, rule.prefix) {
			continue
		}
		for _, pattern := range rule.patterns {
			if strings.Contains(strings.Join(code, "\n"), pattern) {
				out = append(out, rel+": "+pattern)
			}
		}
	}
	return out
}

// sourceFiles 收集全部手写 Go 源码，跳过隐藏目录与依赖目录。
func sourceFiles(t *testing.T) []string {
	files := []string{}
	err := filepath.WalkDir(repoRoot, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		name := entry.Name()
		// 根目录名为 ".."，不能被隐藏目录规则误跳过，否则静态断言空跑。
		if entry.IsDir() && path != repoRoot &&
			(strings.HasPrefix(name, ".") || name == "vendor") {
			return filepath.SkipDir
		}
		if !entry.IsDir() && strings.HasSuffix(name, ".go") {
			files = append(files, path)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("源码树不可读: %v", err)
	}
	return files
}

// TestArchitectureRedlines 断言现有分层依赖单向、生产装配无 Mock 或公开路由。
func TestArchitectureRedlines(t *testing.T) {
	for _, path := range sourceFiles(t) {
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		rel := strings.TrimPrefix(filepath.ToSlash(path), repoRoot+"/")
		if issues := redlineIssues(rel, string(raw)); len(issues) != 0 {
			t.Fatalf("架构红线被突破: %v", issues)
		}
	}
}

// TestRedlineCounterExamples 注入三类反例，断言静态断言按预期失败。
func TestRedlineCounterExamples(t *testing.T) {
	cases := []struct {
		name, rel, text string
	}{
		{"反向依赖注入", "internal/domain/knowledge/rule.go", "package knowledge\nimport \"internal/infrastructure\""},
		{"数据库驱动进领域", "internal/domain/context/rule.go", "package context\nimport \"database/sql\""},
		{"生产装配含 Mock", "cmd/knowledge/wire.go", "package main\nvar fixture = \"mockToken\""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if len(redlineIssues(c.rel, c.text)) == 0 {
				t.Fatal("反例未被架构红线拦下")
			}
		})
	}
}

// TestAssemblyFacetsWired 核对两个装配分面显式分离且空目录已收敛。
func TestAssemblyFacetsWired(t *testing.T) {
	routes, err := os.ReadFile(filepath.Join(repoRoot, "cmd/knowledge/routes.go"))
	if err != nil {
		t.Fatal(err)
	}
	for _, token := range []string{"func productionPorts", "func isolatedPorts", "func assemblyPorts",
		"authority.NewPorts", "authority.FailClosed"} {
		if !strings.Contains(string(routes), token) {
			t.Fatalf("装配分面缺少显式登记: %s", token)
		}
	}
	config, err := os.ReadFile(filepath.Join(repoRoot, "cmd/knowledge/config.go"))
	if err != nil {
		t.Fatal(err)
	}
	for _, token := range []string{"modeProduction", "modeIsolated", "validateProduction", "validateRole"} {
		if !strings.Contains(string(config), token) {
			t.Fatalf("生产校验缺少登记: %s", token)
		}
	}
	for _, dir := range []string{"internal/transport", "internal/infrastructure/postgres"} {
		entries, err := os.ReadDir(filepath.Join(repoRoot, dir))
		if err == nil && len(entries) == 0 {
			t.Fatalf("空分层目录未收敛: %s", dir)
		}
	}
}

// TestKnowledgeBridgeHasNoLoopback 同进程桥接只复用应用端口，不含 HTTP 客户端或回环地址。
func TestKnowledgeBridgeHasNoLoopback(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join(repoRoot, "internal/application/context/knowledge.go"))
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	for _, token := range []string{"NewKnowledgeBridge", "CitationSource", "Source.Retrieve"} {
		if !strings.Contains(text, token) {
			t.Fatalf("同进程应用端口未登记: %s", token)
		}
	}
	for _, forbidden := range []string{"net/http", "http.Client", "127.0.0.1", "localhost"} {
		if strings.Contains(text, forbidden) {
			t.Fatalf("知识桥接出现 HTTP 回环: %s", forbidden)
		}
	}
}

// TestSingleFaultFramework 核对唯一带码错误框架与传输层只取码映射。
func TestSingleFaultFramework(t *testing.T) {
	writers, aliases := 0, 0
	for _, path := range sourceFiles(t) {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		text := string(raw)
		writers += strings.Count(text, "func WriteFault")
		aliases += strings.Count(text, "type Fault = specconst.Fault")
		for _, forbidden := range []string{"errcode", "func WriteError", "type errCode"} {
			if strings.Contains(text, forbidden) {
				t.Fatalf("出现第二套错误框架: %s 含 %s", path, forbidden)
			}
		}
		if strings.Contains(text, "func WriteFault") {
			for _, token := range []string{"f := FaultOf(err)", "f.Message()", "f.Status()"} {
				if !strings.Contains(text, token) {
					t.Fatalf("传输层未按已登记码映射: 缺 %s", token)
				}
			}
			if strings.Contains(text, "err.Error()") || strings.Contains(text, "strings.Contains(") {
				t.Fatal("传输层从错误文案猜码")
			}
		}
	}
	if writers != 1 || aliases != 1 {
		t.Fatalf("错误框架不唯一: WriteFault=%d 别名=%d", writers, aliases)
	}
}

// TestTraceHeadersAreDiagnosticsOnly 追踪头与请求号不参与身份、授权或幂等判定。
func TestTraceHeadersAreDiagnosticsOnly(t *testing.T) {
	scopes := []string{"internal/infrastructure/identity/", "internal/context-access/",
		"internal/application/", "internal/knowledge-access/"}
	forbidden := []string{"traceparent", "tracestate", "HeaderTraceParent",
		"HeaderTraceState", "X-Request-ID"}
	for _, path := range sourceFiles(t) {
		rel := strings.TrimPrefix(filepath.ToSlash(path), repoRoot+"/")
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		matched := false
		for _, scope := range scopes {
			if strings.HasPrefix(rel, scope) {
				matched = true
			}
		}
		if !matched {
			continue
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		for _, token := range forbidden {
			if strings.Contains(string(raw), token) {
				t.Fatalf("追踪头进入身份或授权路径: %s 含 %s", rel, token)
			}
		}
	}
	rule, err := os.ReadFile(filepath.Join(repoRoot, "internal/domain/context/validate.go"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(rule), "X-Request-ID 不得充当本值") ||
		!strings.Contains(string(rule), "IdempotencyKey") {
		t.Fatal("原键与请求号隔离规则缺失")
	}
}

// TestQualityGateOutputsRegistered 核对六项门禁输出登记与缺项不得合并口径。
func TestQualityGateOutputsRegistered(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join(repoRoot, "docs/evidence-baseline.md"))
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	commands := []string{"gofmt -l .", "python3 scripts/check_go_quality.py",
		"go test ./... -count=1", "go vet ./...", "go test -race ./... -count=1",
		"openspec validate dashu-knowledge-dev --strict"}
	for _, cmd := range commands {
		t.Run(cmd, func(t *testing.T) {
			if !strings.Contains(text, cmd) {
				t.Fatalf("门禁输出缺项: %s", cmd)
			}
		})
	}
	for _, token := range []string{"缺项或失败不得合并", "不计为通过", "violations: 0",
		"chinese_comment_ratio: 1.000", "max_function_lines: 78"} {
		if !strings.Contains(text, token) {
			t.Fatalf("门禁达标口径缺登记: %s", token)
		}
	}
}

// TestGroupFiveKeepsCandidatesClosed 本组交付不提级门禁、不注册候选路由或类别。
func TestGroupFiveKeepsCandidatesClosed(t *testing.T) {
	if len(authority.Enabled(false)) != 0 {
		t.Fatal("上下文类别默认未关闭")
	}
	for id, status := range platform.Gates() {
		if status != platform.GatePending || id == "" {
			t.Fatalf("门禁被提级: %s=%s", id, status)
		}
	}
	if len(platform.CandidateRoutes()) != 0 {
		t.Fatal("候选专属路由被注册")
	}
}

// 8.2 复核的只读交付件路径；测试只读源码与台账，不写正式文档或主规格。
const (
	conflictRegisterRel = "docs/conflict-register.md"
	gateRegisterRel     = "docs/gate-pending.md"
	evidenceRel         = "docs/evidence-baseline.md"
	// deltaSpecRel 指向正式移交归档的增量规格，不读取主规格或早期快照。
	deltaSpecRel = "../openspec/changes/archive/2026-12-31-dashu-knowledge-dev/specs"
)

// conflictClasses 是 D10 登记的六类冲突，每行须有登记内容/默认阻断/责任域/所需证据。
var conflictClasses = []string{
	"归属冲突", "方案命名与目录冲突", "协议冲突", "门禁冲突", "历史证据冲突", "版本状态冲突",
}

// deltaSpecs 是合并所需的 5 个增量规格链接；主规格仍由归档与清单责任域维护。
var deltaSpecs = []string{
	"knowledge-access-api", "knowledge-context-resolve", "knowledge-context-maintenance",
	"knowledge-context-persistence", "knowledge-host-assembly",
}

// ledgerRows 返回以指定前缀起头的表格行，供台账逐条静态复核。
func ledgerRows(text, prefix string) []string {
	out := []string{}
	for _, line := range strings.Split(text, "\n") {
		if strings.HasPrefix(line, prefix) {
			out = append(out, line)
		}
	}
	return out
}

// TestGroupEightConflictClassesRegistered 复核六类冲突、SQL 裁决与 C-10 差异登记。
func TestGroupEightConflictClassesRegistered(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join(repoRoot, conflictRegisterRel))
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	for _, class := range conflictClasses {
		t.Run(class, func(t *testing.T) {
			rows := ledgerRows(text, "| "+class+" |")
			if len(rows) != 1 {
				t.Fatalf("冲突类别登记数=%d", len(rows))
			}
			cells := strings.Split(rows[0], "|")
			if len(cells) != 7 {
				t.Fatalf("登记列数=%d", len(cells))
			}
			for _, cell := range cells[1:6] {
				if strings.TrimSpace(cell) == "" {
					t.Fatal("登记内容、默认阻断、责任域或所需证据缺项")
				}
			}
		})
	}
	tokens := []string{"默认阻断", "责任域", "所需证据", "GATE_PENDING", "C-04", "C-10",
		"SQL 入口统一 `schema.sql`", "不静默改写", "不以实现反推规范", "差异只登记不改写"}
	for _, token := range tokens {
		t.Run(token, func(t *testing.T) {
			if !strings.Contains(text, token) {
				t.Fatalf("冲突台账缺登记项: %s", token)
			}
		})
	}
}

// TestGroupEightGateRegisterStillPending 台账恒为 GATE_PENDING，无条目提级或勾选。
func TestGroupEightGateRegisterStillPending(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join(repoRoot, gateRegisterRel))
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	rows := ledgerRows(text, "| `")
	if len(rows) != len(platform.CandidateIDs) {
		t.Fatalf("台账条目数=%d 代码清单数=%d", len(rows), len(platform.CandidateIDs))
	}
	gates := platform.Gates()
	for _, id := range platform.CandidateIDs {
		t.Run(id, func(t *testing.T) {
			if gates[id] != platform.GatePending || !strings.Contains(text, "| `"+id+"`") {
				t.Fatalf("候选状态或台账登记被改动: %s=%s", id, gates[id])
			}
		})
	}
	for _, row := range rows {
		if !strings.HasSuffix(strings.TrimSpace(row), "| `GATE_PENDING` |") {
			t.Fatalf("台账条目被提级: %s", row)
		}
	}
	for _, token := range []string{"- [x]", "GATE_PASSED", "已联签", "已放行"} {
		if strings.Contains(text, token) {
			t.Fatalf("台账出现勾选或提级用语: %s", token)
		}
	}
	if len(platform.CandidateRoutes()) != 0 || len(authority.Enabled(false)) != 0 {
		t.Fatal("候选专属路由或上下文类别默认未关闭")
	}
}

// TestGroupEightNamingPilotAndAssembly 复核 SQL 命名、试点常量、候选坐标与装配边界。
func TestGroupEightNamingPilotAndAssembly(t *testing.T) {
	cases := []struct {
		name   string
		path   string
		tokens []string
	}{
		{"SQL 命名裁决", conflictRegisterRel, []string{"C-04", "SQL 入口统一 `schema.sql`", "唯一入口"}},
		{"试点常量具名", "cmd/knowledge/routes.go", []string{"lockedThreshold", "lockedKeywordWeight",
			"lockedSemanticWeight", "lockedCandidateWindow", "试点初值"}},
		{"候选坐标标注", gateRegisterRel, []string{"IDENTITY_VERIFY_COORDINATE",
			"RETRIEVAL_PILOT_VALUES", "候选坐标", "试点初值"}},
		{"配置注入与拒启", "cmd/knowledge/config.go", []string{"parseActions", "envAudience",
			"validateProduction", "modeProduction"}},
		{"装配不等于放行", gateRegisterRel, []string{"PRODUCTION_SIGNOFF", "装配校验通过只证明可装配"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			raw, err := os.ReadFile(filepath.Join(repoRoot, c.path))
			if err != nil {
				t.Fatal(err)
			}
			for _, token := range c.tokens {
				if !strings.Contains(string(raw), token) {
					t.Fatalf("%s 缺登记项: %s", c.path, token)
				}
			}
		})
	}
	entries, err := os.ReadDir(filepath.Join(repoRoot, "database", "knowledge"))
	if err != nil {
		t.Fatal(err)
	}
	sql := []string{}
	for _, entry := range entries {
		if strings.HasSuffix(entry.Name(), ".sql") {
			sql = append(sql, entry.Name())
		}
	}
	if len(sql) != 1 || sql[0] != "schema.sql" {
		t.Fatalf("SQL 入口不唯一或出现别名: %v", sql)
	}
}

// TestGroupEightFormalDocsReadOnly 复核 5 个增量规格链接与正式文档只读基线。
func TestGroupEightFormalDocsReadOnly(t *testing.T) {
	specRoot := filepath.Join(repoRoot, deltaSpecRel)
	for _, name := range deltaSpecs {
		t.Run(name, func(t *testing.T) {
			if _, err := os.ReadFile(filepath.Join(specRoot, name, "spec.md")); err != nil {
				t.Fatalf("增量规格链接不可读: %v", err)
			}
		})
	}
	for _, path := range sourceFiles(t) {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		code := []string{}
		for _, line := range strings.Split(string(raw), "\n") {
			if !strings.HasPrefix(strings.TrimSpace(line), "//") {
				code = append(code, line)
			}
		}
		for _, token := range []string{"os.WriteFile", "os.Create", "openspec/specs/", "dashu-document/"} {
			if strings.Contains(strings.Join(code, "\n"), token) {
				t.Fatalf("正式文档或主规格被写入: %s 含 %s", path, token)
			}
		}
	}
	raw, err := os.ReadFile(filepath.Join(repoRoot, conflictRegisterRel))
	if err != nil {
		t.Fatal(err)
	}
	for _, token := range []string{"C-09", "文档正文不改", "不触碰、不归因、不作为证据"} {
		if !strings.Contains(string(raw), token) {
			t.Fatalf("只读基线复核缺登记: %s", token)
		}
	}
}

// TestGroupEightHandoffRegistered 核对 8.3 移交件：变更 ID、规格、校验输出、四级证据与阻塞清单。
func TestGroupEightHandoffRegistered(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join(repoRoot, evidenceRel))
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	cases := []struct {
		name   string
		tokens []string
	}{
		{"变更 ID 与规格链接", append([]string{"dashu-knowledge-dev", "合并所需"}, deltaSpecs...)},
		{"严格校验与制品状态", []string{"Change 'dashu-knowledge-dev' is valid",
			"Progress: 4/4 artifacts complete", "openspec status --change \"dashu-knowledge-dev\""}},
		{"四级证据", []string{"模拟", "真实组件集成", "隔离端到端", "正式验收", "证据等级"}},
		{"阻塞清单", []string{"KNOWLEDGE_TEST_POSTGRES_DSN", "go1.24.0", "GATE_PENDING", "阻塞清单"}},
		{"不提级口径", []string{"不写成联签", "真实联验", "生产放行", "移交 ≠ 解除 ≠ 启用"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			for _, token := range c.tokens {
				if !strings.Contains(text, token) {
					t.Fatalf("移交件缺登记项: %s", token)
				}
			}
		})
	}
}
