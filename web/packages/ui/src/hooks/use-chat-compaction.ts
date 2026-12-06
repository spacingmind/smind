import { useCallback, useEffect, useState } from "react";

import type { Chat, ChatCompaction } from "@/lib/types";
import type { WsClientLike } from "@/lib/ws-client";

/**
 * The chat's compacted view (#1151): `chat.compact`, `chat.compactRestore` and `chat.compactions` behind the
 * Compact action and the compaction banner. The chat's own `compaction` field is the starting point; a call's
 * result overrides it until the chat prop changes (the daemon's chat.updated event brings the same fact).
 */
export function useChatCompaction(client: WsClientLike | null, chat: Chat) {
  const [override, setOverride] = useState<{ chatId: number; value: ChatCompaction | null } | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [history, setHistory] = useState<ChatCompaction[] | null>(null);

  // A new chat tab or a fresh chat.updated drops the local override.
  useEffect(() => {
    setOverride(null);
    setError(null);
  }, [chat.ID, chat.compaction?.id]);

  const compaction = override && override.chatId === chat.ID ? override.value : (chat.compaction ?? null);

  const refreshHistory = useCallback(async () => {
    if (!client) return;
    try {
      const res = await client.call<{ items: ChatCompaction[] }>("chat.compactions", { chatId: chat.ID });
      setHistory(res.items);
    } catch {
      setHistory(null);
    }
  }, [client, chat.ID]);

  const run = useCallback(
    async (fn: () => Promise<ChatCompaction | null>): Promise<boolean> => {
      if (!client) {
        setError("no daemon connection");
        return false;
      }
      setBusy(true);
      setError(null);
      try {
        const value = await fn();
        setOverride({ chatId: chat.ID, value });
        setHistory(null);
        return true;
      } catch (e) {
        setError(e instanceof Error ? e.message : String(e));
        return false;
      } finally {
        setBusy(false);
      }
    },
    [client, chat.ID],
  );

  const compact = useCallback(
    (keepTurns?: number) =>
      run(async () => (await client!.call<{ compaction: ChatCompaction }>("chat.compact", { chatId: chat.ID, ...(keepTurns ? { keepTurns } : {}) })).compaction),
    [run, client, chat.ID],
  );
  const restore = useCallback(
    () => run(async () => (await client!.call<{ compaction: ChatCompaction }>("chat.compactRestore", { chatId: chat.ID }), null)),
    [run, client, chat.ID],
  );

  return { compaction, busy, error, history, refreshHistory, compact, restore };
}
