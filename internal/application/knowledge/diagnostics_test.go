package knowledgeapp

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/dashu-ai-lab/dashu-knowledge/internal/domain/knowledge"
	"github.com/dashu-ai-lab/dashu-knowledge/internal/platform/specconst"
)

// TestFaultOrOnlyRegisteredCodes 层间错误只保留已登记码与可安全展示描述。
func TestFaultOrOnlyRegisteredCodes(t *testing.T) {
	cases := []struct {
		name     string
		err      error
		fallback specconst.Fault
		want     specconst.Fault
	}{
		{"已登记码直接沿用", specconst.NotFound, specconst.PolicyDown, specconst.NotFound},
		{"跨层包装沿用原码", fmt.Errorf("%w: 权威裁决", specconst.Forbidden),
			specconst.PolicyDown, specconst.Forbidden},
		{"未知错误收敛为兜底码", errors.New("raw upstream text"),
			specconst.DependencyDown, specconst.DependencyDown},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, ok := faultOr(c.err, c.fallback).(specconst.Fault)
			if !ok || got != c.want || !strings.Contains(got.Error(), got.Message()) {
				t.Fatalf("异常未同时带错误码与描述: %v", got)
			}
			if strings.Contains(got.Error(), "raw upstream text") {
				t.Fatal("上游原文进入了对外描述")
			}
		})
	}
}

// TestRetrievalRejectsBilledFields 检索请求不接收厂商密钥或费用预算字段。
func TestRetrievalRejectsBilledFields(t *testing.T) {
	cases := []struct {
		name, body string
	}{
		{"厂商密钥", `{"resource_ids":["kb-01"],"query":"检查","api_key":"secret"}`},
		{"费用预算", `{"resource_ids":["kb-01"],"query":"检查","budget":"100"}`},
		{"旧别名", `{"knowledge_base_refs":["kb-01"],"query":"检查","top_k":10}`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if _, err := knowledge.DecodeRetrieval([]byte(c.body)); err != specconst.InvalidFormat {
				t.Fatalf("未拒绝越界字段: %v", err)
			}
		})
	}
}

// TestDiagnosticsCarryOnlyCorrelationIDs 结构化日志只记非敏感关联标识。
func TestDiagnosticsCarryOnlyCorrelationIDs(t *testing.T) {
	service, err := os.ReadFile("service.go")
	if err != nil {
		t.Fatal(err)
	}
	middleware, err := os.ReadFile("../../platform/middleware.go")
	if err != nil {
		t.Fatal(err)
	}
	text := string(service) + string(middleware)
	for _, token := range []string{"func faultOr", "platform.LogStep", "HeaderRequestID"} {
		if !strings.Contains(text, token) {
			t.Fatalf("诊断缺少关联标识登记: %s", token)
		}
	}
	logLines := []string{}
	for _, line := range strings.Split(string(service), "\n") {
		if strings.Contains(line, "platform.LogStep") {
			logLines = append(logLines, line)
		}
	}
	if len(logLines) == 0 {
		t.Fatal("检索链路缺少核心步骤日志")
	}
	for _, sensitive := range []string{"in.Query", "in.Excerpt", "Bearer:", "X-Task-Delegation"} {
		for _, line := range logLines {
			if strings.Contains(line, sensitive) {
				t.Fatalf("诊断路径含敏感原文或凭据: %s", sensitive)
			}
		}
	}
}
