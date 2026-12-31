// Package knowledge 保存知识访问领域的纯契约与校验规则，不依赖框架或数据库。
// 所有字段、边界与错误分类以 openapi.knowledge-v1-review.yaml 与知识访问附件 §6 为准。
package knowledge

import (
	"bytes"
	"encoding/json"
	"io"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/dashu-ai-lab/dashu-knowledge/internal/platform"
	"github.com/dashu-ai-lab/dashu-knowledge/internal/platform/specconst"
)

// DocumentVersion 是权威文档版本引用；digest 是版本摘要而非片段正文摘要。
type DocumentVersion struct {
	ID        string `json:"id"`
	VersionID string `json:"version_id"`
	Digest    string `json:"digest"`
}

// Citation 是受管、可再次验权的精确版本引用，字段不得由索引伪造。
type Citation struct {
	ID          string          `json:"id"`
	Document    DocumentVersion `json:"document"`
	Title       string          `json:"title"`
	Excerpt     string          `json:"excerpt"`
	SourceRef   string          `json:"source_ref"`
	FragmentRef string          `json:"fragment_ref"`
	Position    string          `json:"position"`
	UpdatedAt   string          `json:"updated_at"`
}

// CitationList 是有限结果集；next_cursor 固定为 null，不代表分页能力。
type CitationList struct {
	Items      []Citation `json:"items"`
	NextCursor *string    `json:"next_cursor"`
}

// RetrievalInput 是迁移评审请求的唯一正文形状，不接受旧 Governance 别名。
type RetrievalInput struct {
	ResourceIDs []string `json:"resource_ids"`
	Query       string   `json:"query"`
	ProjectRef  *string  `json:"project_ref"`
	Limit       *int     `json:"limit"`
}

// EffectiveLimit 返回最终条数上限；省略时取契约默认值。
func (in RetrievalInput) EffectiveLimit() int {
	if in.Limit == nil {
		return specconst.DefaultLimit
	}
	return *in.Limit
}

// DecodeRetrieval 严格解析正文：未知字段、重复键或结构错误均为 400001。
// 解析与取值校验分离，避免把格式错误误报为业务参数非法。
func DecodeRetrieval(body []byte) (RetrievalInput, error) {
	var in RetrievalInput
	if !utf8.Valid(body) || !bytes.HasPrefix(bytes.TrimSpace(body), []byte("{")) {
		return in, specconst.InvalidFormat
	}
	if err := platform.ScanShape(json.NewDecoder(bytes.NewReader(body)), 0); err != nil {
		return in, err
	}
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.DisallowUnknownFields()
	dec.UseNumber()
	if err := dec.Decode(&in); err != nil {
		return in, specconst.InvalidFormat
	}
	if _, err := dec.Token(); err != io.EOF {
		return in, specconst.InvalidFormat
	}
	return in, in.Validate()
}

// Validate 校验必填、唯一性与边界：缺参 400002，越界或重复 400003。
func (in RetrievalInput) Validate() error {
	if len(in.ResourceIDs) == 0 || strings.TrimSpace(in.Query) == "" {
		return specconst.Missing
	}
	if len(in.ResourceIDs) > specconst.MaxResourceIDs ||
		utf8.RuneCountInString(in.Query) > specconst.MaxQueryRunes {
		return specconst.Invalid
	}
	seen := map[string]bool{}
	for _, id := range in.ResourceIDs {
		if !ValidID(id) || seen[id] {
			return specconst.Invalid
		}
		seen[id] = true
	}
	if in.ProjectRef != nil && !ValidID(*in.ProjectRef) {
		return specconst.Invalid
	}
	if in.Limit != nil && (*in.Limit < 1 || *in.Limit > specconst.MaxLimit) {
		return specconst.Invalid
	}
	return nil
}

// ValidID 是契约 id 的纯规则：1–128 个 ASCII 允许字符，不含控制符与路径分隔。
func ValidID(s string) bool {
	if s == "" || utf8.RuneCountInString(s) > specconst.MaxIdentifierLen {
		return false
	}
	for _, r := range s {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' ||
			r >= '0' && r <= '9' || strings.ContainsRune("_.:-", r) {
			continue
		}
		return false
	}
	return true
}

// ValidDigest 校验 sha256: 加 64 位小写十六进制的权威版本摘要格式。
func ValidDigest(s string) bool {
	if !strings.HasPrefix(s, specconst.DigestPrefix) ||
		len(s) != specconst.DigestPrefixLen+specconst.DigestHexLen {
		return false
	}
	for _, r := range s[specconst.DigestPrefixLen:] {
		if r < '0' || r > '9' && (r < 'a' || r > 'f') {
			return false
		}
	}
	return true
}

// ValidateCitation 在返回前复核输出字段：不合法即视为上游不符契约。
// 该校验不授予读取权限，只保证不泄露伪造的标题、片段或版本摘要。
func ValidateCitation(c Citation) error {
	if !ValidID(c.ID) || !ValidID(c.Document.ID) || !ValidID(c.Document.VersionID) ||
		!ValidDigest(c.Document.Digest) || !ValidID(c.SourceRef) || !ValidID(c.FragmentRef) {
		return specconst.BadUpstream
	}
	if !utf8.ValidString(c.Title) || !utf8.ValidString(c.Excerpt) ||
		!utf8.ValidString(c.Position) ||
		utf8.RuneCountInString(c.Title) < 1 ||
		utf8.RuneCountInString(c.Title) > specconst.MaxTitleRunes ||
		utf8.RuneCountInString(c.Excerpt) < 1 ||
		utf8.RuneCountInString(c.Excerpt) > specconst.MaxExcerptRunes ||
		utf8.RuneCountInString(c.Position) > specconst.MaxTitleRunes {
		return specconst.BadUpstream
	}
	if _, err := time.Parse(time.RFC3339Nano, c.UpdatedAt); err != nil {
		return specconst.BadUpstream
	}
	if !strings.HasSuffix(c.UpdatedAt, "Z") && !strings.HasSuffix(c.UpdatedAt, "+00:00") {
		return specconst.BadUpstream
	}
	return nil
}
