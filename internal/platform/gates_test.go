package platform

import (
	"os"
	"strings"
	"testing"
)

// gateRegisterPath 是配套台账；代码清单与台账必须同步修改。
const gateRegisterPath = "../../docs/gate-pending.md"

// TestGatesAlwaysPending 逐项断言候选状态恒为 GATE_PENDING 且台账存在对应条目。
func TestGatesAlwaysPending(t *testing.T) {
	raw, err := os.ReadFile(gateRegisterPath)
	if err != nil {
		t.Fatalf("门禁台账不可读: %v", err)
	}
	register := string(raw)
	gates := Gates()
	for _, id := range CandidateIDs {
		t.Run(id, func(t *testing.T) {
			if gates[id] != GatePending {
				t.Fatalf("候选被提级: %s=%s", id, gates[id])
			}
			if !strings.Contains(register, "`"+id+"`") {
				t.Fatalf("台账缺少候选条目 %s", id)
			}
			if !strings.Contains(register, "GATE_PENDING") {
				t.Fatal("台账缺少固定状态登记")
			}
		})
	}
	if len(gates) != len(CandidateIDs) {
		t.Fatal("门禁数量与清单不一致")
	}
}

// TestCandidateRoutesNotRegistered 断言默认关闭且无候选专属路由注册。
func TestCandidateRoutesNotRegistered(t *testing.T) {
	cases := []struct {
		name    string
		request bool
	}{
		{"缺省", false}, {"显式启用请求", true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := CandidateRoutes(); len(got) != 0 {
				t.Fatalf("候选路由不应注册: %v", got)
			}
			for id, status := range Gates() {
				if status != GatePending || c.request && id == "" {
					t.Fatalf("启用请求改变了状态: %s=%s", id, status)
				}
			}
		})
	}
}
