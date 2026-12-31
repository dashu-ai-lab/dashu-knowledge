package platform

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/dashu-ai-lab/dashu-knowledge/internal/platform/specconst"
)

// TestMeasureLimitsSeparately 逐类量测载荷、时限与条数上限，不折叠成单一最大值。
func TestMeasureLimitsSeparately(t *testing.T) {
	cases := []struct {
		name  string
		usage Usage
	}{
		{"64 KiB 请求体", Usage{RequestBytes: specconst.MaxRequestBody + 1}},
		{"响应字节", Usage{ResponseBytes: specconst.MaxResponseBody + 1}},
		{"类内条数", Usage{PerKindItems: specconst.MaxLimit + 1}},
		{"跨类条数", Usage{CrossKindItems: specconst.MaxLimit*specconst.MaxContextKinds + 1}},
		{"10 秒截止", Usage{Elapsed: specconst.RequestDeadline + time.Second}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := MeasureLimits(c.usage)
			if err != specconst.Invalid {
				t.Fatalf("单项命中未按已登记码拒绝: %v", err)
			}
			if !strings.Contains(err.Error(), specconst.Invalid.Message()) {
				t.Fatalf("异常未带错误描述: %v", err)
			}
		})
	}
}

// TestMeasureLimitsMultiHit 多上限同时命中时列全部类别，不静默截断必需材料。
func TestMeasureLimitsMultiHit(t *testing.T) {
	err := MeasureLimits(Usage{
		RequestBytes: specconst.MaxRequestBody + 1, ResponseBytes: specconst.MaxResponseBody + 1,
		PerKindItems:   specconst.MaxLimit + 1,
		CrossKindItems: specconst.MaxLimit*specconst.MaxContextKinds + 1,
		Elapsed:        specconst.RequestDeadline + time.Second,
	})
	var multi *LimitsError
	if !errors.As(err, &multi) {
		t.Fatalf("多重命中未显式报错: %v", err)
	}
	want := []string{HitRequestBody, HitResponseBody, HitPerKind, HitCrossKind, HitDeadline}
	if len(multi.Hits) != len(want) {
		t.Fatalf("命中类别不全: %v", multi.Hits)
	}
	for _, hit := range want {
		if !strings.Contains(strings.Join(multi.Hits, ","), hit) {
			t.Fatalf("缺少命中类别 %s", hit)
		}
	}
	if FaultOf(err) != specconst.Invalid || !strings.Contains(err.Error(), specconst.Invalid.Message()) {
		t.Fatalf("多重命中未带已登记码与描述: %v", err)
	}
}
