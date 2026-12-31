package platform

import (
	"bytes"
	"encoding/json"
	"io"
	"strings"
	"unicode/utf8"

	"github.com/dashu-ai-lab/dashu-knowledge/internal/platform/specconst"
)

// DecodeStrict 严格解析请求正文：未知字段、重复键、显式 null 与深层嵌套一律拒绝。
// 形状解析与业务取值校验分离，避免把结构错误误报为参数非法。
func DecodeStrict(body []byte, target any) error {
	if !utf8.Valid(body) || !bytes.HasPrefix(bytes.TrimSpace(body), []byte("{")) {
		return specconst.InvalidFormat
	}
	if err := ScanShape(json.NewDecoder(bytes.NewReader(body)), 0); err != nil {
		return err
	}
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.DisallowUnknownFields()
	if err := dec.Decode(target); err != nil {
		return specconst.InvalidFormat
	}
	if _, err := dec.Token(); err != io.EOF {
		return specconst.InvalidFormat
	}
	return nil
}

// ScanShape 在正式解码前拒绝重复键、null、非小写键名与过深结构，供各域契约复用。
// 只检查结构与键名，不解释业务值，避免格式问题被误判为参数非法。
func ScanShape(dec *json.Decoder, depth int) error {
	if depth > specconst.MaxJSONDepth {
		return specconst.InvalidFormat
	}
	token, err := dec.Token()
	if err != nil || token == nil {
		return specconst.InvalidFormat
	}
	switch token {
	case json.Delim('{'):
		seen := map[string]bool{}
		for dec.More() {
			key, keyErr := dec.Token()
			name, ok := key.(string)
			if keyErr != nil || !ok || seen[name] || name != strings.ToLower(name) {
				return specconst.InvalidFormat
			}
			seen[name] = true
			if err = ScanShape(dec, depth+1); err != nil {
				return err
			}
		}
		if _, err = dec.Token(); err != nil {
			return specconst.InvalidFormat
		}
	case json.Delim('['):
		for dec.More() {
			if err = ScanShape(dec, depth+1); err != nil {
				return err
			}
		}
		if _, err = dec.Token(); err != nil {
			return specconst.InvalidFormat
		}
	}
	return nil
}
