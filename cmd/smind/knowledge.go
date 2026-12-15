package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/spacingmind/smind/internal/knowledge"
)

// smind knowledge (#1298): manage and query per-workspace knowledge indexes.

const knowledgeUsage = `usage:
  smind knowledge search --workspace <id> [--source doc|plan|handoff|memory] [--limit <n>] [--json] <query...>
  smind knowledge rebuild --workspace <id> [--json]
  smind knowledge status --workspace <id> [--json]`

func cmdKnowledge(args []string) int {
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, knowledgeUsage)
		return 2
	}
	switch args[0] {
	case "search":
		return cmdKnowledgeSearch(args[1:])
	case "rebuild":
		return cmdKnowledgeRebuild(args[1:])
	case "status":
		return cmdKnowledgeStatus(args[1:])
	case "-h", "--help", "help":
		fmt.Println(knowledgeUsage)
		return 0
	}
	fmt.Fprintf(os.Stderr, "smind knowledge: unknown subcommand %q\n%s\n", args[0], knowledgeUsage)
	return 2
}

func knowledgeCall(sub, method string, params, out any) int {
	client, err := dialDaemon(context.Background())
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	defer client.Close()
	if err := client.Call(context.Background(), method, params, out); err != nil {
		fmt.Fprintf(os.Stderr, "smind knowledge %s: %v\n", sub, err)
		return 1
	}
	return 0
}

func cmdKnowledgeSearch(args []string) int {
	fs := flag.NewFlagSet("knowledge search", flag.ContinueOnError)
	wsID := fs.Int64("workspace", 0, "workspace id")
	sources := fs.String("source", "", "comma-separated sources: doc,plan,handoff,memory")
	limit := fs.Int("limit", 0, "max results")
	asJSON := fs.Bool("json", false, "output JSON")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	query := strings.TrimSpace(strings.Join(fs.Args(), " "))
	if *wsID <= 0 || query == "" {
		fmt.Fprintln(os.Stderr, "smind knowledge search: --workspace and <query> are required")
		return 2
	}
	params := map[string]any{"workspaceId": *wsID, "query": query}
	if *limit > 0 {
		params["limit"] = *limit
	}
	if strings.TrimSpace(*sources) != "" {
		var list []string
		for _, s := range strings.Split(*sources, ",") {
			if s = strings.TrimSpace(s); s != "" {
				list = append(list, s)
			}
		}
		if len(list) > 0 {
			params["sources"] = list
		}
	}
	var out knowledge.SearchResponse
	if code := knowledgeCall("search", "knowledge.search", params, &out); code != 0 {
		return code
	}
	if *asJSON {
		b, _ := json.MarshalIndent(out, "", "  ")
		fmt.Println(string(b))
		return 0
	}
	fmt.Printf("mode=%s freshness=%s docs=%d chunks=%d matches=%d\n",
		out.Mode, out.Freshness.Status, out.Freshness.DocCount, out.Freshness.ChunkCount, out.TotalMatches)
	if out.FallbackReason != "" {
		fmt.Printf("fallback: %s\n", out.FallbackReason)
	}
	for _, r := range out.Untrusted.Results {
		fmt.Printf("[%s] %s (score=%.4f)\n", r.Source, r.Citation, r.Score)
		for _, line := range strings.Split(r.Snippet, "\n") {
			fmt.Printf("  %s\n", line)
		}
	}
	return 0
}

func cmdKnowledgeRebuild(args []string) int {
	fs := flag.NewFlagSet("knowledge rebuild", flag.ContinueOnError)
	wsID := fs.Int64("workspace", 0, "workspace id")
	asJSON := fs.Bool("json", false, "output JSON")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if *wsID <= 0 {
		fmt.Fprintln(os.Stderr, "smind knowledge rebuild: --workspace is required")
		return 2
	}
	var out knowledge.RebuildResult
	if code := knowledgeCall("rebuild", "knowledge.rebuild", map[string]any{"workspaceId": *wsID}, &out); code != 0 {
		return code
	}
	if *asJSON {
		b, _ := json.MarshalIndent(out, "", "  ")
		fmt.Println(string(b))
		return 0
	}
	fmt.Printf("workspace %d rebuilt: status=%s docs=%d chunks=%d journalSeq=%d (%dms)\n",
		out.WorkspaceID, out.Freshness.Status, out.Freshness.DocCount, out.Freshness.ChunkCount, out.Freshness.LastJournalSeq, out.DurationMs)
	return 0
}

func cmdKnowledgeStatus(args []string) int {
	fs := flag.NewFlagSet("knowledge status", flag.ContinueOnError)
	wsID := fs.Int64("workspace", 0, "workspace id")
	asJSON := fs.Bool("json", false, "output JSON")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if *wsID <= 0 {
		fmt.Fprintln(os.Stderr, "smind knowledge status: --workspace is required")
		return 2
	}
	var out struct {
		WorkspaceID int64               `json:"workspaceId"`
		Freshness   knowledge.Freshness `json:"freshness"`
	}
	if code := knowledgeCall("status", "knowledge.status", map[string]any{"workspaceId": *wsID}, &out); code != 0 {
		return code
	}
	if *asJSON {
		b, _ := json.MarshalIndent(out, "", "  ")
		fmt.Println(string(b))
		return 0
	}
	indexed := "never"
	if out.Freshness.LastIndexedAt != nil {
		indexed = out.Freshness.LastIndexedAt.UTC().Format(time.RFC3339)
	}
	fmt.Printf("workspace %d: freshness=%s lastIndexed=%s docs=%d chunks=%d journal=%d/%d\n",
		out.WorkspaceID, out.Freshness.Status, indexed, out.Freshness.DocCount, out.Freshness.ChunkCount,
		out.Freshness.LastJournalSeq, out.Freshness.HeadJournalSeq)
	if out.Freshness.EmbeddingProvider != "" {
		fmt.Printf("embedding: %s (%s)\n", out.Freshness.EmbeddingProvider, out.Freshness.EmbeddingModel)
	}
	if out.Freshness.LastError != "" {
		fmt.Printf("lastError: %s\n", out.Freshness.LastError)
	}
	return 0
}
