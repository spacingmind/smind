package knowledge

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"strings"
	"time"
)

// Embedder computes dense vector embeddings for text chunks and queries.
// Optional: a nil Embedder disables semantic search and uses SQLite FTS5
// keyword search only.
type Embedder interface {
	Name() string
	Model() string
	Embed(ctx context.Context, texts []string) ([][]float32, error)
}

// EmbeddingConfig configures the optional embedding provider.
type EmbeddingConfig struct {
	Provider  string
	Model     string
	BaseURL   string
	APIKeyEnv string
	Timeout   time.Duration
}

// NewEmbedder builds an Embedder from cfg. When Provider is empty, "off", or
// "none", it returns (nil, nil) so keyword-only search is used.
func NewEmbedder(cfg EmbeddingConfig) (Embedder, error) {
	prov := strings.ToLower(strings.TrimSpace(cfg.Provider))
	if prov == "" || prov == "off" || prov == "none" {
		return nil, nil
	}
	timeout := cfg.Timeout
	if timeout <= 0 {
		timeout = 10 * time.Second
	}

	switch prov {
	case "openai", "ollama", "openai-compatible":
		baseURL := strings.TrimRight(strings.TrimSpace(cfg.BaseURL), "/")
		model := strings.TrimSpace(cfg.Model)
		apiKeyEnv := strings.TrimSpace(cfg.APIKeyEnv)
		switch prov {
		case "openai":
			if baseURL == "" {
				baseURL = "https://api.openai.com/v1"
			}
			if model == "" {
				model = "text-embedding-3-small"
			}
			if apiKeyEnv == "" {
				apiKeyEnv = "OPENAI_API_KEY"
			}
		case "ollama":
			if baseURL == "" {
				baseURL = "http://127.0.0.1:11434/v1"
			}
			if model == "" {
				model = "nomic-embed-text"
			}
		case "openai-compatible":
			if baseURL == "" {
				return nil, fmt.Errorf("knowledge embedding: baseUrl is required for provider %q", prov)
			}
			if model == "" {
				return nil, fmt.Errorf("knowledge embedding: model is required for provider %q", prov)
			}
		}
		return &openAICompatEmbedder{
			provider:  prov,
			model:     model,
			endpoint:  baseURL + "/embeddings",
			apiKeyEnv: apiKeyEnv,
			client:    &http.Client{Timeout: timeout},
		}, nil
	default:
		return nil, fmt.Errorf("knowledge embedding: unsupported provider %q (off, openai, ollama, openai-compatible)", cfg.Provider)
	}
}

type openAICompatEmbedder struct {
	provider  string
	model     string
	endpoint  string
	apiKeyEnv string
	client    *http.Client
}

func (e *openAICompatEmbedder) Name() string  { return e.provider }
func (e *openAICompatEmbedder) Model() string { return e.model }

func (e *openAICompatEmbedder) Embed(ctx context.Context, texts []string) ([][]float32, error) {
	if len(texts) == 0 {
		return nil, nil
	}
	payload, err := json.Marshal(map[string]any{
		"model": e.model,
		"input": texts,
	})
	if err != nil {
		return nil, fmt.Errorf("marshal embedding request: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, e.endpoint, bytes.NewReader(payload))
	if err != nil {
		return nil, fmt.Errorf("build embedding request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	if e.apiKeyEnv != "" {
		if key := strings.TrimSpace(os.Getenv(e.apiKeyEnv)); key != "" {
			req.Header.Set("Authorization", "Bearer "+key)
		}
	}

	resp, err := e.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("embedding request failed: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 16*1024*1024))
	if err != nil {
		return nil, fmt.Errorf("read embedding response: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		msg := strings.TrimSpace(string(body))
		if len(msg) > 200 {
			msg = msg[:200]
		}
		return nil, fmt.Errorf("embedding provider %s returned HTTP %d: %s", e.provider, resp.StatusCode, msg)
	}

	var parsed struct {
		Data []struct {
			Index     int       `json:"index"`
			Embedding []float32 `json:"embedding"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, fmt.Errorf("decode embedding response: %w", err)
	}
	if len(parsed.Data) != len(texts) {
		return nil, fmt.Errorf("embedding response count = %d, want %d", len(parsed.Data), len(texts))
	}
	out := make([][]float32, len(texts))
	for _, d := range parsed.Data {
		if d.Index < 0 || d.Index >= len(texts) {
			return nil, fmt.Errorf("embedding response index %d out of range", d.Index)
		}
		out[d.Index] = d.Embedding
	}
	return out, nil
}

// CosineSimilarity computes cosine similarity in [-1, 1] between two equal-length vectors.
func CosineSimilarity(a, b []float32) float64 {
	if len(a) == 0 || len(a) != len(b) {
		return 0
	}
	var dot, normA, normB float64
	for i := range a {
		fa, fb := float64(a[i]), float64(b[i])
		dot += fa * fb
		normA += fa * fa
		normB += fb * fb
	}
	if normA == 0 || normB == 0 {
		return 0
	}
	return dot / (math.Sqrt(normA) * math.Sqrt(normB))
}
