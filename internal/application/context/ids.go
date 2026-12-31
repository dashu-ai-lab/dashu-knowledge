package contextapp

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"time"

	"github.com/dashu-ai-lab/dashu-knowledge/internal/platform/specconst"
)

// invalidatedNow 由服务端给出失效时点，不接受客户端自报时间。
func invalidatedNow() string { return time.Now().UTC().Format(time.RFC3339Nano) }

// stableID 按原键与内容派生稳定标识，前缀区分条目与版本。
func stableID(prefix, seed string) string {
	sum := sha256.Sum256([]byte(seed))
	return prefix + hex.EncodeToString(sum[:])[:specconst.SpanIDHexLen]
}

// versionDigest 由服务端写入内容计算权威版本摘要，不接受客户端摘要。
func versionDigest(value any) string {
	raw, err := json.Marshal(value)
	if err != nil {
		return ""
	}
	return DigestOf(raw)
}

// envelope 把对外详情序列化为可重放稳定回执，失败时返回带登记错误码的异常。
func envelope(value any) ([]byte, error) {
	raw, err := json.Marshal(value)
	if err != nil {
		return nil, fmt.Errorf("%w: 回执序列化失败", specconst.Internal)
	}
	return raw, nil
}
