package knowledgeaccess

import (
	"os"
	"strings"
	"testing"
)

// reviewContractPath 是只读的 OpenAPI 迁移评审稿，不作为已冻结契约。
const reviewContractPath = "../../openapi.knowledge-v1-review.yaml"

// TestReviewContractStaticCheck 以评审稿只读基准核对两项路径、字段、错误码与旧别名。
func TestReviewContractStaticCheck(t *testing.T) {
	raw, err := os.ReadFile(reviewContractPath)
	if err != nil {
		t.Fatalf("评审稿不可读: %v", err)
	}
	text := string(raw)
	cases := []struct {
		name     string
		required []string
	}{
		{"私有前缀与两项路径", []string{"url: /internal/v1", "/knowledge/retrievals:",
			"/knowledge/citations/{citation_id}:", "retrieveAuthorizedKnowledge",
			"readAuthorizedCitation"}},
		{"请求与响应字段", []string{"resource_ids", "query", "project_ref", "limit",
			"next_cursor", "citation_id", "source_ref", "fragment_ref", "updated_at", "digest"}},
		{"已登记错误码", []string{"400001", "400002", "400003", "401001", "401002",
			"403001", "404001", "502001", "503002", "503003", "504001"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			for _, token := range c.required {
				if !strings.Contains(text, token) {
					t.Fatalf("评审稿缺少登记项: %s", token)
				}
			}
		})
	}
	for _, legacy := range []string{"knowledge_base_refs", "top_k", "governance-knowledge-access",
		"citation_ref", "snippet", "query_id", "Hit"} {
		if strings.Contains(text, legacy) {
			t.Fatalf("评审稿出现旧 Governance 别名: %s", legacy)
		}
	}
	if strings.Count(text, "operationId:") != 2 {
		t.Fatal("操作标识数量与两项迁移操作不符")
	}
}
