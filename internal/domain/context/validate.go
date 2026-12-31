package contextdomain

import (
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/dashu-ai-lab/dashu-knowledge/internal/domain/knowledge"
	"github.com/dashu-ai-lab/dashu-knowledge/internal/platform/specconst"
)

var confidencePattern = regexp.MustCompile(`^(0(\.[0-9]+)?|1(\.0+)?)$`)

// ValidShort 校验 1–256 字符短文本，不接受全空白或非法 UTF-8。
func ValidShort(s string) bool {
	return utf8.ValidString(s) && utf8.RuneCountInString(s) >= 1 &&
		utf8.RuneCountInString(s) <= specconst.MaxShortRunes && strings.TrimSpace(s) != ""
}

// ValidText 校验 1–4096 字符正文，失效回执不经过此校验。
func ValidText(s string) bool {
	return utf8.ValidString(s) && utf8.RuneCountInString(s) >= 1 &&
		utf8.RuneCountInString(s) <= specconst.MaxTextRunes
}

// ValidUTC 接受 UTC RFC 3339，偏移非零或未知一律拒绝。
func ValidUTC(s string) bool {
	if !strings.HasSuffix(s, "Z") && !strings.HasSuffix(s, "+00:00") {
		return false
	}
	_, err := time.Parse(time.RFC3339Nano, s)
	return err == nil
}

// ValidConfidence 只接受 0..1 十进制字符串，避免浮点歧义。
func ValidConfidence(s string) bool { return confidencePattern.MatchString(s) }

// ValidRef 精确引用三字段均必填，digest 必须是权威版本摘要。
func ValidRef(r Ref) bool {
	return knowledge.ValidID(r.ID) && knowledge.ValidID(r.VersionID) && knowledge.ValidDigest(r.Digest)
}

// NormalizeTerm 由服务端规范化词项，不把客户端值直接当唯一性依据。
func NormalizeTerm(s string) string { return strings.ToLower(strings.TrimSpace(s)) }

// ValidateScope 校验范围枚举与稳定引用，PERSONAL 不允许自动提升。
func ValidateScope(kind ScopeKind, ref string) error {
	switch kind {
	case ScopePersonal, ScopeTeam, ScopeEnterprise, ScopeProject:
	default:
		return specconst.Invalid
	}
	if !knowledge.ValidID(ref) {
		return specconst.Invalid
	}
	return nil
}

// ScopeNeedsApproval 只有个人范围可免批准；共享范围必须绑定批准引用。
func ScopeNeedsApproval(kind ScopeKind) bool { return kind != ScopePersonal }

// ValidateApproval 共享范围缺批准引用按缺参处理，个人范围不得携带批准引用。
func ValidateApproval(kind ScopeKind, ref string) error {
	if ScopeNeedsApproval(kind) && ref == "" {
		return specconst.Missing
	}
	if !ScopeNeedsApproval(kind) && ref != "" {
		return specconst.Invalid
	}
	if ref != "" && !knowledge.ValidID(ref) {
		return specconst.Invalid
	}
	return nil
}

// StrongTag 只允许单个带双引号的强 ETag；缺头、弱标签、通配符与列表分开报错。
func StrongTag(header string) (string, error) {
	if header == "" {
		return "", specconst.Missing
	}
	if len(header) < 3 || !strings.HasPrefix(header, `"`) || !strings.HasSuffix(header, `"`) {
		return "", specconst.Invalid
	}
	tag := header[1 : len(header)-1]
	if tag == "" || strings.HasPrefix(header, "W/") || strings.ContainsAny(tag, `"*,\`) ||
		strings.ContainsAny(tag, " \t\r\n") {
		return "", specconst.Invalid
	}
	return tag, nil
}

// IdempotencyKey 校验原键；X-Request-ID 不得充当本值。
func IdempotencyKey(header string) (string, error) {
	if header == "" {
		return "", specconst.Missing
	}
	if !knowledge.ValidID(header) {
		return "", specconst.Invalid
	}
	return header, nil
}

// ValidateSourceEvent 只接受实际源权威提供的可证事件坐标。
func ValidateSourceEvent(event string, fromAuthority bool) error {
	if !fromAuthority {
		return specconst.Forbidden
	}
	if event == "" {
		return specconst.Missing
	}
	if !knowledge.ValidID(event) {
		return specconst.Invalid
	}
	return nil
}
