package platform

// 门禁与候选状态是固定登记值，开发线只登记不提级；移交不等于解除或启用。
const GatePending = "GATE_PENDING"

// CandidateIDs 与 docs/gate-pending.md 的清单逐项对应，两侧必须同步修改。
var CandidateIDs = []string{
	"KN_G1_AUDIENCE", "KN_G2_BINDING", "KN_G3_EVIDENCE", "KN_G4_HANDOFF",
	"KN_G5_CANDIDATES", "CONTEXT_CANDIDATES", "TASK_MATERIALS_HANDOFF",
	"BILLED_RETRIEVAL_MODEL", "RETRIEVAL_PILOT_VALUES", "IDENTITY_VERIFY_COORDINATE",
	"KDB_Q_QUESTIONS", "KDB_G_GATES", "RELEASE_CASES", "PRODUCTION_SIGNOFF",
}

// Gates 返回逐项状态；显式启用请求不改变登记值，不用作放行证据。
func Gates() map[string]string {
	out := make(map[string]string, len(CandidateIDs))
	for _, id := range CandidateIDs {
		out[id] = GatePending
	}
	return out
}

// CandidateRoutes 返回候选专属路由；本变更的候选默认关闭、不注册任何路由。
func CandidateRoutes() []string { return []string{} }
