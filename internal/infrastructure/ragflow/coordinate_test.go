package ragflow

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestRetrievalCoordinateIsPilot 锁定配置只作试点初值，不接收厂商字段或密钥。
func TestRetrievalCoordinateIsPilot(t *testing.T) {
	if retrievalPath != "/api/v1/retrieval" {
		t.Fatalf("检索坐标与登记不符: %s", retrievalPath)
	}
	raw, err := os.ReadFile("client.go")
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	for _, token := range []string{"cfg.BilledModel", "c.Config.CandidateWindow",
		"c.Config.Threshold", "c.Config.KeywordWeight", "c.Config.SemanticWeight"} {
		if !strings.Contains(text, token) {
			t.Fatalf("锁定配置未具名注入: %s", token)
		}
	}
	if strings.Contains(text, "api_key") || strings.Contains(text, "budget") {
		t.Fatal("检索适配器接收了厂商密钥或费用预算字段")
	}
	routes, err := os.ReadFile(filepath.Join("..", "..", "..", "cmd", "knowledge", "routes.go"))
	if err != nil {
		t.Fatal(err)
	}
	for _, token := range []string{"lockedCandidateWindow", "lockedThreshold",
		"lockedKeywordWeight", "lockedSemanticWeight", "试点初值"} {
		if !strings.Contains(string(routes), token) {
			t.Fatalf("试点初值未具名登记: %s", token)
		}
	}
	contract, err := os.ReadFile(filepath.Join("..", "..", "domain", "knowledge", "contract.go"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(contract), "top_k") {
		t.Fatal("对外契约恢复了旧 top_k 别名")
	}
}
