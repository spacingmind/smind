package wsapi

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"sync"
	"time"

	"github.com/spacingmind/smind/internal/toolcache"
)

// cacheUsageParams is cache.usage's params: paths asks for each root's
// directory in the answer (left out by default).
type cacheUsageParams struct {
	Paths bool `json:"paths,omitempty"`
}

// cacheUsageResult is the wire shape of cache.usage (#1452).
type cacheUsageResult struct {
	Roots []toolcache.Usage `json:"roots"`
	// Warn is set when the Go build cache is above WarnBytes.
	Warn      bool  `json:"warn,omitempty"`
	WarnBytes int64 `json:"warnBytes"`
	// Budget is what cache.trim trims the Go build cache to by default.
	Budget int64 `json:"budget"`
}

// cacheTrimParams is cache.trim's params. BudgetBytes defaults to
// toolcache.DefaultBudget; nothing is removed unless Apply is set.
type cacheTrimParams struct {
	BudgetBytes *int64 `json:"budgetBytes,omitempty"`
	Apply       bool   `json:"apply,omitempty"`
}

// AttachCache wires the shared toolchain caches into the API (#1452): it
// registers cache.usage and cache.trim over the roots roots returns (read on
// every call, so a changed environment is picked up). Both are human-only
// like scratch.*: a run-scoped (agent) caller is refused, and plugin sessions
// are denied by the "cache." never-list prefix. Only the Go build cache is
// ever trimmed; the module cache is protected. Call it once, before the API
// serves any connection, like AttachScratch.
func (a *API) AttachCache(roots func() []toolcache.Root) {
	var mu sync.Mutex // one trim at a time
	a.hs["cache.usage"] = handleCacheUsage(roots)
	a.hs["cache.trim"] = handleCacheTrim(roots, &mu)
}

func handleCacheUsage(roots func() []toolcache.Root) handlerFunc {
	return func(_ context.Context, rc *requestContext, raw json.RawMessage) (any, error) {
		if rc != nil && rc.runScoped {
			return nil, &rpcCodeError{code: codeForbidden, msg: "cache.usage is not available to agents"}
		}
		var p cacheUsageParams
		if len(raw) > 0 && string(raw) != "null" {
			if err := json.Unmarshal(raw, &p); err != nil {
				return nil, &rpcCodeError{code: codeInvalid, msg: "cache.usage: " + err.Error()}
			}
		}
		res := cacheUsageResult{Roots: []toolcache.Usage{}, WarnBytes: toolcache.WarnBytes, Budget: toolcache.DefaultBudget}
		now := time.Now()
		for _, r := range roots() {
			u := toolcache.Measure(r, now)
			if !p.Paths {
				u.Path = ""
			}
			if r.Name == toolcache.GoBuild && u.Total.Bytes > toolcache.WarnBytes {
				res.Warn = true
			}
			res.Roots = append(res.Roots, u)
		}
		return res, nil
	}
}

func handleCacheTrim(roots func() []toolcache.Root, mu *sync.Mutex) handlerFunc {
	return func(_ context.Context, rc *requestContext, raw json.RawMessage) (any, error) {
		if rc != nil && rc.runScoped {
			return nil, &rpcCodeError{code: codeForbidden, msg: "cache.trim is not available to agents"}
		}
		var p cacheTrimParams
		if len(raw) > 0 && string(raw) != "null" {
			if err := json.Unmarshal(raw, &p); err != nil {
				return nil, &rpcCodeError{code: codeInvalid, msg: "cache.trim: " + err.Error()}
			}
		}
		budget := toolcache.DefaultBudget
		if p.BudgetBytes != nil {
			budget = *p.BudgetBytes
		}
		if budget < 0 {
			return nil, &rpcCodeError{code: codeInvalid, msg: "cache.trim: budgetBytes must not be negative"}
		}
		var build string
		var protect []string
		for _, r := range roots() {
			if r.Name == toolcache.GoBuild && r.Trimmable {
				build = r.Path
			} else {
				protect = append(protect, r.Path)
			}
		}
		if build == "" {
			return nil, &rpcCodeError{code: codeUnavailable, msg: "cache.trim: no Go build cache is configured"}
		}
		mu.Lock()
		defer mu.Unlock()
		res, err := toolcache.TrimGoBuild(build, budget, p.Apply, protect)
		if err != nil {
			return nil, fmt.Errorf("cache.trim: %w", err)
		}
		if res.Applied {
			log.Printf("cache: trimmed %d file(s), %d bytes of the Go build cache (%d failed)", res.Evict.Files, res.Evict.Bytes, res.Failed)
		}
		return res, nil
	}
}
