package platform

import (
	"bytes"
	"encoding/json"
	"testing"

	"github.com/dashu-ai-lab/dashu-knowledge/internal/platform/specconst"
)

// strictFixture 是传输层测试夹具，不代表领域契约模型。
type strictFixture struct {
	Term       string `json:"term"`
	Definition string `json:"definition"`
}

// TestDecodeStrict 覆盖未知字段、重复键、显式 null、非对象与合法正文。
func TestDecodeStrict(t *testing.T) {
	cases := []struct {
		name, body string
		want       error
	}{
		{"合法", `{"term":"部署","definition":"说明"}`, nil},
		{"未知字段", `{"term":"部署","top_k":2}`, specconst.InvalidFormat},
		{"重复键", `{"term":"部署","term":"发布"}`, specconst.InvalidFormat},
		{"显式 null", `{"term":null}`, specconst.InvalidFormat},
		{"非小写键名", `{"Term":"部署"}`, specconst.InvalidFormat},
		{"非对象", `[]`, specconst.InvalidFormat},
		{"尾部多余正文", `{"term":"部署"} {}`, specconst.InvalidFormat},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var in strictFixture
			if err := DecodeStrict([]byte(c.body), &in); err != c.want {
				t.Fatalf("错误=%v 期望=%v", err, c.want)
			}
			if c.want == nil && in.Term != "部署" {
				t.Fatalf("合法正文未解析: %+v", in)
			}
		})
	}
}

// TestScanShape 供各域契约复用的形状扫描，深度上限与嵌套结构分别核对。
func TestScanShape(t *testing.T) {
	cases := []struct {
		name, body string
		want       error
	}{
		{"嵌套数组", `{"items":[{"id":"a"}]}`, nil},
		{"深层超限", `{"a":[{"b":[{"c":[{"d":[{"e":[{"f":[{"g":1}]}]}]}]}]}]}`, specconst.InvalidFormat},
		{"嵌套重复键", `{"items":[{"id":"a","id":"b"}]}`, specconst.InvalidFormat},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := ScanShape(json.NewDecoder(bytes.NewReader([]byte(c.body))), 0)
			if err != c.want {
				t.Fatalf("错误=%v 期望=%v", err, c.want)
			}
		})
	}
}
