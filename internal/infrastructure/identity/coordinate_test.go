package identity

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestVerifyCoordinateIsCandidate 验真路径仍是候选坐标，受众与动作由配置注入。
func TestVerifyCoordinateIsCandidate(t *testing.T) {
	if verifyPath != "/internal/v1/identity/verifications" {
		t.Fatalf("验真坐标与登记不符: %s", verifyPath)
	}
	raw, err := os.ReadFile("client.go")
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	for _, token := range []string{"c.Audience", "cred.Action", "cred.Delegation",
		"func mapStatus", "func mapOutboundError"} {
		if !strings.Contains(text, token) {
			t.Fatalf("身份适配器缺少候选坐标接线: %s", token)
		}
	}
	for _, forbidden := range []string{"governance-knowledge-access", "Authorization"} {
		if strings.Contains(text, forbidden) {
			t.Fatalf("身份适配器硬编码了旧受众或转发桌面令牌: %s", forbidden)
		}
	}
	platform, err := os.ReadFile(filepath.Join("..", "..", "platform", "http.go"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(platform), "HeaderChallenge") {
		t.Fatal("401 响应缺少 WWW-Authenticate 挑战头")
	}
}
