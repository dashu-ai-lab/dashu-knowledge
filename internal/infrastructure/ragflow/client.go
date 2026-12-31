// Package ragflow 实现锁定版本的原生检索 HTTP 适配器。
// 检索方式、候选窗口、阈值与混合权重由服务端权威配置注入，不接收客户端厂商字段。
package ragflow

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/dashu-ai-lab/dashu-knowledge/internal/application"
	"github.com/dashu-ai-lab/dashu-knowledge/internal/domain/knowledge"
	"github.com/dashu-ai-lab/dashu-knowledge/internal/platform/specconst"
)

const (
	retrievalPath   = "/api/v1/retrieval"
	outboundTimeout = 3 * time.Second
)

// Config 是已锁定 v1.1.0 检索配置的可注入快照；收费模型路线保持关闭。
type Config struct {
	SemanticWeight  float64
	KeywordWeight   float64
	Threshold       float64
	CandidateWindow int
	Rerank          bool
	BilledModel     bool
}

// Client 只持有基址与 HTTP 客户端，不保存厂商长期密钥或员工令牌。
type Client struct {
	BaseURL string
	Config  Config
	HTTP    *http.Client
}

type retrievalRequest struct {
	DatasetIDs          []string `json:"dataset_ids"`
	Question            string   `json:"question"`
	TopK                int      `json:"top_k"`
	SimilarityThreshold float64  `json:"similarity_threshold"`
	KeywordWeight       float64  `json:"keyword_similarity_weight"`
	VectorWeight        float64  `json:"vector_similarity_weight"`
	Rerank              bool     `json:"rerank,omitempty"`
}

type chunk struct {
	ID          string `json:"id"`
	DocumentID  string `json:"document_id"`
	VersionID   string `json:"version_id"`
	Digest      string `json:"digest"`
	DatasetID   string `json:"dataset_id"`
	SourceRef   string `json:"source_ref"`
	FragmentRef string `json:"fragment_ref"`
}

type retrievalResponse struct {
	Code int `json:"code"`
	Data struct {
		Chunks []chunk `json:"chunks"`
	} `json:"data"`
}

// New 构造检索适配器，未验收的收费模型路线显式拒绝启用。
func New(baseURL string, cfg Config) (*Client, error) {
	if !strings.HasPrefix(baseURL, "https://") || cfg.BilledModel {
		return nil, fmt.Errorf("%w: RAGFlow 基址未登记或收费路线未验收", specconst.Internal)
	}
	return &Client{BaseURL: strings.TrimSuffix(baseURL, "/"), Config: cfg,
		HTTP: &http.Client{Timeout: outboundTimeout}}, nil
}

// Search 每个可共同检索组执行一次原生召回，仅返回未信任候选标识。
func (c *Client) Search(ctx context.Context, _ application.Principal,
	req application.SearchRequest) ([]application.Candidate, error) {
	if req.Group == "" || len(req.DatasetIDs) == 0 || req.Question == "" || req.Limit < 1 {
		return nil, specconst.Invalid
	}
	body, err := json.Marshal(c.request(req))
	if err != nil {
		return nil, specconst.Internal
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+retrievalPath,
		bytes.NewReader(body))
	if err != nil {
		return nil, specconst.DependencyDown
	}
	httpReq.Header.Set(specconst.HeaderContentType, specconst.JSONMediaType)
	resp, err := c.HTTP.Do(httpReq)
	if err != nil {
		return nil, mapOutboundError(ctx, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, mapStatus(resp.StatusCode)
	}
	var out retrievalResponse
	if err = json.NewDecoder(io.LimitReader(resp.Body, specconst.MaxRequestBody)).Decode(&out); err != nil ||
		out.Code != 0 {
		return nil, specconst.BadUpstream
	}
	return c.candidates(req, out.Data.Chunks)
}

// request 把可信范围映射为 dataset 与原生检索配置，不透传客户端字段。
func (c *Client) request(req application.SearchRequest) retrievalRequest {
	return retrievalRequest{
		DatasetIDs: req.DatasetIDs, Question: req.Question,
		TopK: c.Config.CandidateWindow, SimilarityThreshold: c.Config.Threshold,
		KeywordWeight: c.Config.KeywordWeight, VectorWeight: c.Config.SemanticWeight,
		Rerank: c.Config.Rerank,
	}
}

// candidates 校验候选形状：不合法即上游不符契约，不参与权限或摘要判定。
func (c *Client) candidates(req application.SearchRequest, chunks []chunk) ([]application.Candidate, error) {
	out := make([]application.Candidate, 0, len(chunks))
	seen := map[string]bool{}
	for _, item := range chunks {
		if !knowledge.ValidID(item.ID) || !knowledge.ValidID(item.DocumentID) ||
			!knowledge.ValidID(item.VersionID) || !knowledge.ValidDigest(item.Digest) ||
			!knowledge.ValidID(item.DatasetID) || !knowledge.ValidID(item.SourceRef) ||
			!knowledge.ValidID(item.FragmentRef) || seen[item.ID] ||
			!contains(req.DatasetIDs, item.DatasetID) {
			return nil, specconst.BadUpstream
		}
		seen[item.ID] = true
		out = append(out, application.Candidate{
			ID: item.ID, VersionID: item.VersionID, Digest: item.Digest,
			Group: req.Group, SourceRef: item.SourceRef, FragmentRef: item.FragmentRef,
			DatasetID: item.DatasetID,
		})
	}
	return out, nil
}

func contains(items []string, want string) bool {
	for _, item := range items {
		if item == want {
			return true
		}
	}
	return false
}

// mapStatus 按责任映射；能力不足与超时不互换，也不外传上游原文。
func mapStatus(status int) error {
	switch status {
	case http.StatusGatewayTimeout:
		return specconst.UpstreamTimeout
	case http.StatusBadGateway:
		return specconst.BadUpstream
	case http.StatusServiceUnavailable:
		return specconst.DependencyDown
	default:
		return specconst.DependencyDown
	}
}

func mapOutboundError(ctx context.Context, err error) error {
	if errors.Is(ctx.Err(), context.DeadlineExceeded) ||
		errors.Is(err, context.DeadlineExceeded) {
		return specconst.UpstreamTimeout
	}
	return specconst.DependencyDown
}
