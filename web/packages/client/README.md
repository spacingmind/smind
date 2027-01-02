# `@smind/client`

Small, zero-dependency TypeScript client for the `smind` daemon's WebSocket RPC API. Works in Node 22+ and Bun.

## Usage

`connect()` reads `SMIND_HOME` (default `~/.smind`) for `config.yaml` (port / `SMIND_LISTEN`) and the `token` file (`SMIND_TOKEN`), matching the `smind` CLI. You can also pass `{ url, token }` explicitly.

```ts
import { connect, RpcError } from "@smind/client";

const client = await connect();

try {
  const workspaces = await client.workspaces.list();
  if (workspaces.length === 0) {
    throw new Error("Add a workspace first");
  }

  const task = await client.tasks.create({
    workspaceId: workspaces[0].ID,
    title: "Summarize README",
  });

  const { suggestions } = await client.models.suggest({ kind: "quick" });
  const pick = suggestions[0];
  if (!pick) {
    throw new Error("No available model");
  }

  const started = await client.runs.start({
    taskId: task.ID,
    provider: pick.provider,
    model: pick.model,
    prompt: "Summarize README.md in three bullets.",
  });

  if ("runId" in started) {
    for await (const ev of client.runs.events(started.runId)) {
      if (ev.event === "chunk") {
        process.stdout.write((ev.params as { text: string }).text);
      }
    }
  }

  // Raw RPC call for any daemon method not wrapped above.
  const status = await client.call("run.list", { taskId: task.ID });
  console.log(status);
} catch (err) {
  if (err instanceof RpcError) {
    console.error(`daemon error (${err.code ?? "no code"}): ${err.message}`);
  } else {
    throw err;
  }
} finally {
  client.close();
}
```

## API

- `connect({ url?, token?, signal? })`
- `client.workspaces.list()`
- `client.tasks.create(params)` / `tasks.list(params)` / `tasks.archive(id | params)`
- `client.runs.start(params)` / `runs.stop(runId)` / `runs.wait(runId)` / `runs.events(runId)`
- `client.models.suggest(params)`
- `client.providers.list(params?)`
- `client.call(method, params?, options?)`
- `client.close()`
