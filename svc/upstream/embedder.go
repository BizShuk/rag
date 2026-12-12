// Package upstream 是外部元件的 client; 供應商細節只在這裡.
package upstream

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"
)

const embedBatch = 32

// Embedder 呼叫 OpenAI 相容的 /embeddings.
type Embedder struct {
	base, model string
	dim         int
	client      *http.Client
}

func NewEmbedder(base, model string, dim int, timeout time.Duration) *Embedder {
	return &Embedder{base: base, model: model, dim: dim, client: &http.Client{Timeout: timeout}}
}

// Model 是模型名稱, 用於快取 key.
func (e *Embedder) Model() string { return e.model }

// Embed 把文字轉成向量, 順序與輸入相同.
func (e *Embedder) Embed(ctx context.Context, texts []string) ([][]float32, error) {
	out := make([][]float32, 0, len(texts))
	for start := 0; start < len(texts); start += embedBatch {
		vectors, err := e.batch(ctx, texts[start:min(start+embedBatch, len(texts))])
		if err != nil {
			return nil, err
		}
		out = append(out, vectors...)
	}
	return out, nil
}

func (e *Embedder) batch(ctx context.Context, texts []string) ([][]float32, error) {
	body, err := json.Marshal(map[string]any{"model": e.model, "input": texts})
	if err != nil {
		return nil, fmt.Errorf("upstream.Embed: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, e.base+"/embeddings", bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("upstream.Embed: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := e.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("upstream.Embed: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return nil, fmt.Errorf("upstream.Embed: %s: %s", resp.Status, msg)
	}
	var parsed struct {
		Data []struct {
			Index     int       `json:"index"`
			Embedding []float32 `json:"embedding"`
		} `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&parsed); err != nil {
		return nil, fmt.Errorf("upstream.Embed: %w", err)
	}
	out := make([][]float32, len(texts))
	for _, d := range parsed.Data {
		if d.Index < 0 || d.Index >= len(out) || len(d.Embedding) != e.dim {
			return nil, fmt.Errorf("upstream.Embed: 回應不符 (index %d, 維度 %d, 預期 %d)", d.Index, len(d.Embedding), e.dim)
		}
		out[d.Index] = d.Embedding
	}
	for i, v := range out {
		if v == nil {
			return nil, fmt.Errorf("upstream.Embed: 第 %d 筆沒有向量", i)
		}
	}
	return out, nil
}
