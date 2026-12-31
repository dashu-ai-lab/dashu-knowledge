package ragflow

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/dashu-ai-lab/dashu-knowledge/internal/application"
	"github.com/dashu-ai-lab/dashu-knowledge/internal/platform/specconst"
)

var chunkBody = `{"code":0,"data":{"chunks":[{"id":"cit-01","document_id":"doc-01",` +
	`"version_id":"ver-01","digest":"sha256:` + strings.Repeat("a", specconst.DigestHexLen) + `",` +
	`"dataset_id":"ds-01","source_ref":"source-01","fragment_ref":"frag-01"}]}}`

func baseRequest() application.SearchRequest {
	return application.SearchRequest{
		Group: "group-a", DatasetIDs: []string{"ds-01"}, Question: "部署手册", Limit: 10,
	}
}

func TestSearch(t *testing.T) {
	cases := []struct {
		name   string
		status int
		body   string
		calls  int
		want   error
	}{
		{"同组一次召回", 200, chunkBody, 1, nil},
		{"合法空命中", 200, `{"code":0,"data":{"chunks":[]}}`, 1, nil},
		{"上游不符契约", 200, `{"code":0,"data":{"chunks":[{"id":"bad/id"}]}}`, 1, specconst.BadUpstream},
		{"非成功业务码", 200, `{"code":500,"data":{}}`, 1, specconst.BadUpstream},
		{"坏响应结构", 200, `{bad`, 1, specconst.BadUpstream},
		{"上游超时状态", 504, `timeout`, 1, specconst.UpstreamTimeout},
		{"必需依赖不可用", 503, `down`, 1, specconst.DependencyDown},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var got retrievalRequest
			calls := 0
			srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls++
				_ = json.NewDecoder(r.Body).Decode(&got)
				w.WriteHeader(c.status)
				_, _ = w.Write([]byte(c.body))
			}))
			defer srv.Close()
			client, err := New(srv.URL, Config{
				SemanticWeight: 0.3, KeywordWeight: 0.7, Threshold: 0.2, CandidateWindow: 20,
			})
			if err != nil {
				t.Fatal(err)
			}
			client.HTTP = srv.Client()
			out, err := client.Search(context.Background(), application.Principal{}, baseRequest())
			if err != c.want || calls != c.calls {
				t.Fatalf("错误=%v 调用次数=%d 期望=%v/%d", err, calls, c.want, c.calls)
			}
			if c.want == nil && (got.Question != "部署手册" || len(got.DatasetIDs) != 1 ||
				got.TopK != 20 || got.SimilarityThreshold != 0.2 ||
				got.KeywordWeight != 0.7 || got.VectorWeight != 0.3) {
				t.Fatalf("服务端锁定配置未生效: %+v", got)
			}
			if c.name == "同组一次召回" && (len(out) != 1 || out[0].Group != "group-a") {
				t.Fatalf("候选形状不符: %+v", out)
			}
		})
	}
}

func TestHeterogeneousGroupsDoNotShareScores(t *testing.T) {
	calls := 0
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		_, _ = w.Write([]byte(chunkBody))
	}))
	defer srv.Close()
	client, err := New(srv.URL, Config{CandidateWindow: 20})
	if err != nil {
		t.Fatal(err)
	}
	client.HTTP = srv.Client()
	for _, group := range []string{"group-a", "group-b"} {
		req := baseRequest()
		req.Group = group
		out, err := client.Search(context.Background(), application.Principal{}, req)
		if err != nil || len(out) != 1 || out[0].Group != group {
			t.Fatalf("异构组候选=%+v 错误=%v", out, err)
		}
	}
	if calls != 2 {
		t.Fatalf("每个兼容组应各召回一次，实际=%d", calls)
	}
}

func TestOutboundTimeout(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(50 * time.Millisecond)
		_, _ = w.Write([]byte(chunkBody))
	}))
	defer srv.Close()
	client, err := New(srv.URL, Config{CandidateWindow: 20})
	if err != nil {
		t.Fatal(err)
	}
	c := srv.Client()
	c.Timeout = 5 * time.Millisecond
	client.HTTP = c
	_, err = client.Search(context.Background(), application.Principal{}, baseRequest())
	if err != specconst.UpstreamTimeout {
		t.Fatalf("出站超时映射错误: %v", err)
	}
}

func TestBilledModelRouteClosed(t *testing.T) {
	if _, err := New("https://ragflow.invalid", Config{BilledModel: true}); err == nil {
		t.Fatal("未验收收费检索路线必须拒绝启用")
	}
}
