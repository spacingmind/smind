import { useEffect, useId, useRef, useState, type KeyboardEvent } from "react";

import { ForgeSettingsLink, isForgeSetupCode } from "@/components/git/forge-settings-link";
import { Alert } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { LoadingRows } from "@/components/ui/loading-rows";
import { SegmentedControl } from "@/components/ui/segmented-control";
import { StatusBadge } from "@/components/ui/status-badge";
import { useForgeRepos } from "@/hooks/use-forge-repos";
import { daemonSentence, hostLabelInSentence } from "@/lib/daemon-sentence";
import { formatRelativeTime } from "@/lib/relative-time";
import type { ForgeRepoItem } from "@/lib/types";
import { cn } from "@/lib/utils";
import type { WsClient } from "@/lib/ws-client";

interface ForgeRpcError {
  code?: string;
  data?: { retryAt?: string };
}

function retryAtMsOf(error: unknown): number | null {
  const raw = (error as ForgeRpcError | null)?.data?.retryAt;
  if (typeof raw !== "string" || raw === "") return null;
  const parsed = Date.parse(raw);
  return Number.isFinite(parsed) ? parsed : null;
}

export function GitHubRepoPicker({ client, hostName, disabled = false, onPick, onNavigateSettings, onClose }: {
  client: WsClient | null;
  hostName: string;
  disabled?: boolean;
  onPick: (repo: ForgeRepoItem, protocol: "https" | "ssh") => void;
  onNavigateSettings?: () => void;
  onClose?: () => void;
}) {
  const [text, setText] = useState("");
  const [query, setQuery] = useState("");
  const [protocol, setProtocol] = useState<"https" | "ssh">("https");
  const [active, setActive] = useState(0);
  const [nowMs, setNowMs] = useState(() => Date.now());
  const keyboardNavRef = useRef(false);
  const listId = useId();
  useEffect(() => {
    const timer = setTimeout(() => setQuery(text.trim()), 300);
    return () => clearTimeout(timer);
  }, [text]);
  const search = useForgeRepos({ client, query, enabled: !disabled });
  const items = search.data?.pages.flatMap((page) => page.items) ?? [];
  const activeIndex = Math.min(active, Math.max(0, items.length - 1));
  const code = (search.error as ForgeRpcError | null)?.code;
  const retryAtMs = search.isError && code === "forge_rate_limited" ? retryAtMsOf(search.error) : null;
  const retryBlocked = retryAtMs !== null && nowMs < retryAtMs;

  useEffect(() => {
    if (retryAtMs === null) return;
    const waitMs = retryAtMs - Date.now();
    if (waitMs <= 0) {
      setNowMs(Date.now());
      return;
    }
    const timer = setTimeout(() => setNowMs(Date.now()), waitMs);
    return () => clearTimeout(timer);
  }, [retryAtMs]);

  useEffect(() => {
    if (!keyboardNavRef.current || items.length === 0) return;
    keyboardNavRef.current = false;
    document.getElementById(`${listId}-${activeIndex}`)?.scrollIntoView?.({ block: "nearest" });
  }, [activeIndex, items.length, listId]);

  function handleKeyDown(e: KeyboardEvent<HTMLInputElement>) {
    if (e.key === "Escape") {
      e.preventDefault();
      e.stopPropagation();
      onClose?.();
    }
    if (e.key === "Enter") e.preventDefault();
    if (disabled || search.isError || items.length === 0) return;
    if (e.key === "ArrowDown" || e.key === "ArrowUp") {
      e.preventDefault();
      keyboardNavRef.current = true;
      setActive((activeIndex + (e.key === "ArrowDown" ? 1 : -1) + items.length) % items.length);
    } else if (e.key === "Enter") {
      onPick(items[activeIndex]!, protocol);
    }
  }

  return (
    <div data-testid="github-repo-picker" className="grid min-w-0 gap-2 rounded-lg border border-border p-2">
      <SegmentedControl
        options={[{ value: "https", label: "HTTPS" }, { value: "ssh", label: "SSH" }]}
        value={protocol} onChange={setProtocol} label="Clone URL format" disabled={disabled} testId="github-repo-protocol"
      />
      <Input
        autoFocus data-testid="github-repo-search" role="combobox" aria-label="Search GitHub repositories"
        aria-expanded aria-controls={listId} aria-activedescendant={!search.isError && items.length ? `${listId}-${activeIndex}` : undefined}
        placeholder="Search GitHub repositories" value={text} disabled={disabled}
        onChange={(e) => { setText(e.target.value); setActive(0); }} onKeyDown={handleKeyDown}
      />
      <div id={listId} role="listbox" aria-label="GitHub repositories" data-testid="github-repo-list" className="max-h-56 overflow-y-auto">
        {search.isError ? isForgeSetupCode(code) ? (
          <Alert variant="warning" description={code === "forge_cli_missing" ? `The GitHub CLI (gh) isn't installed on ${hostLabelInSentence(hostName)}.` : `GitHub isn't signed in on ${hostLabelInSentence(hostName)}.`}>
            <ForgeSettingsLink testId="github-repo-settings-link" onNavigate={onNavigateSettings} />
          </Alert>
        ) : (
          <Alert variant="error" testId="github-repo-error" description={daemonSentence(search.error.message)}>
            <Button
              type="button"
              variant="quiet"
              size="sm"
              data-testid="github-repo-retry"
              disabled={disabled || retryBlocked || search.isFetching}
              onClick={() => void search.refetch()}
            >
              {retryBlocked ? "Rate limited" : "Try again"}
            </Button>
          </Alert>
        ) : search.isPending ? (
          <div data-testid="github-repo-loading"><LoadingRows label="Loading repositories…" /></div>
        ) : items.length === 0 ? (
          <p role="status" data-testid="github-repo-empty" className="p-2 text-ui-sm text-foreground-muted">
            {query ? `No repositories match “${query}”.` : "No repositories found."}
          </p>
        ) : items.map((repo, index) => (
          <div key={repo.fullName} id={`${listId}-${index}`} role="option" aria-selected={index === activeIndex} aria-disabled={disabled}
            data-testid="github-repo-item" onMouseDown={(e) => e.preventDefault()}
            onMouseMove={() => !disabled && setActive(index)} onClick={() => !disabled && onPick(repo, protocol)}
            className={cn("grid cursor-pointer gap-1 rounded-md p-2 text-ui-sm", index === activeIndex && "bg-menu-hover", disabled && "pointer-events-none opacity-50")}>
            <div className="flex min-w-0 items-center gap-2">
              <span className="min-w-0 flex-1 truncate font-medium">{repo.fullName}</span>
              <StatusBadge status="neutral">{repo.private ? "Private" : "Public"}</StatusBadge>
            </div>
            {repo.description && <p className="truncate text-foreground-muted">{repo.description}</p>}
            <span className="text-ui-xs text-foreground-muted">{formatRelativeTime(repo.updatedAt)}</span>
          </div>
        ))}
      </div>
      {search.hasNextPage && !search.isError && <Button type="button" variant="quiet" data-testid="github-repo-load-more" disabled={disabled || search.isFetchingNextPage} onClick={() => void search.fetchNextPage()}>
        {search.isFetchingNextPage ? "Loading…" : "Load more"}
      </Button>}
    </div>
  );
}
