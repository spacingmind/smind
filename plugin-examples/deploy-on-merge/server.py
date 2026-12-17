#!/usr/bin/env python3
"""deploy-on-merge: tell the Human when a pull request has merged.

The plugin watches one pull request through the GitHub REST API. Once it has
merged, it calls the host's inbox.notify (capability ui.notify), which adds a
text-only row to the smind Inbox. The row says the update is the Human's to
run. This plugin never starts a process and never runs `smind update`: it has
no way to, because a notice carries no action.

Protocol: LSP-framed JSON-RPC 2.0 on stdin/stdout. Logs go to stderr
(`smind plugin logs deploy-on-merge`).
"""
import json
import sys
import threading
import urllib.request

settings = {}
_send_lock = threading.Lock()
_pending = {}
_pending_lock = threading.Lock()
_next_id = [0]


def log(text):
    print(text, file=sys.stderr, flush=True)


def read_message():
    length = None
    while True:
        line = sys.stdin.buffer.readline()
        if not line:
            return None
        line = line.strip()
        if not line:
            break
        key, _, value = line.partition(b":")
        if key.strip().lower() == b"content-length":
            length = int(value.strip())
    if length is None:
        return None
    return json.loads(sys.stdin.buffer.read(length))


def send(message):
    body = json.dumps(message).encode("utf-8")
    with _send_lock:
        sys.stdout.buffer.write(b"Content-Length: %d\r\n\r\n" % len(body) + body)
        sys.stdout.buffer.flush()


def call_host(method, params, timeout=15):
    """Sends one request to smind and waits for its answer."""
    with _pending_lock:
        _next_id[0] += 1
        mid = "p%d" % _next_id[0]
        waiter = {"event": threading.Event(), "msg": None}
        _pending[mid] = waiter
    send({"jsonrpc": "2.0", "id": mid, "method": method, "params": params})
    if not waiter["event"].wait(timeout):
        with _pending_lock:
            _pending.pop(mid, None)
        raise RuntimeError("%s: no answer from smind" % method)
    msg = waiter["msg"]
    if msg.get("error"):
        raise RuntimeError("%s: %s" % (method, msg["error"].get("message")))
    return msg.get("result")


def fetch_pull():
    repo = (settings.get("repo") or "").strip()
    number = int(settings.get("pr") or 0)
    if not repo or number <= 0:
        return None
    req = urllib.request.Request(
        "https://api.github.com/repos/%s/pulls/%d" % (repo, number),
        headers={"Accept": "application/vnd.github+json", "User-Agent": "smind-deploy-on-merge"},
    )
    token = settings.get("token")
    if token:
        req.add_header("Authorization", "Bearer " + token)
    with urllib.request.urlopen(req, timeout=15) as resp:
        return json.loads(resp.read().decode("utf-8"))


def evaluate(pull):
    """Notifies once per merged pull request and merge commit."""
    if not isinstance(pull, dict):
        return {"merged": False, "notified": False}
    merged = bool(pull.get("merged") or pull.get("merged_at"))
    if not merged:
        return {"merged": False, "notified": False}
    number = pull.get("number") or settings.get("pr") or 0
    sha = (pull.get("merge_commit_sha") or "")[:12]
    base = ((pull.get("base") or {}).get("ref")) or "its base branch"
    repo = settings.get("repo") or ((pull.get("base") or {}).get("repo") or {}).get("full_name") or "the repository"
    key = "merged:%s:%s" % (number, sha)
    res = call_host("inbox.notify", {
        "key": key,
        "title": "PR #%s merged into %s" % (number, base),
        "body": "%s now has the change. The update is yours to run: smind update --from-source" % repo,
    })
    added = bool((res or {}).get("added"))
    log("pull #%s merged; inbox notice %s" % (number, "added" if added else "already there"))
    return {"merged": True, "notified": added, "key": (res or {}).get("key")}


def check(params):
    pull = (params or {}).get("pull")
    if pull is None:
        pull = fetch_pull()
    return evaluate(pull)


def poller(stop):
    while True:
        seconds = float(settings.get("pollSeconds") or 0)
        if seconds <= 0:
            return
        if stop.wait(max(seconds, 30)):
            return
        try:
            pull = fetch_pull()
            if pull is not None and evaluate(pull)["merged"]:
                return  # one merge, one notice: nothing left to watch
        except Exception as err:  # noqa: BLE001 - a poll failure is only logged
            log("poll failed: %s" % err)


def handle(msg):
    method, mid = msg.get("method"), msg.get("id")
    try:
        if method == "rpc.check":
            send({"jsonrpc": "2.0", "id": mid, "result": check(msg.get("params"))})
        elif mid is not None:
            send({"jsonrpc": "2.0", "id": mid, "error": {"code": -32601, "message": "method not found: %s" % method}})
    except Exception as err:  # noqa: BLE001
        if mid is not None:
            send({"jsonrpc": "2.0", "id": mid, "error": {"code": -32603, "message": str(err)}})


def main():
    global settings
    stop = threading.Event()
    while True:
        msg = read_message()
        if msg is None:
            stop.set()
            return
        if "method" not in msg:  # an answer to one of our own requests
            with _pending_lock:
                waiter = _pending.pop(msg.get("id"), None)
            if waiter:
                waiter["msg"] = msg
                waiter["event"].set()
            continue
        method = msg.get("method")
        if method == "plugin.initialize":
            settings = (msg.get("params") or {}).get("settings") or {}
            log("deploy-on-merge ready: repo=%r pr=%r" % (settings.get("repo"), settings.get("pr")))
            send({"jsonrpc": "2.0", "id": msg.get("id"), "result": {}})
            threading.Thread(target=poller, args=(stop,), daemon=True).start()
        elif method == "plugin.shutdown":
            stop.set()
            return
        else:
            threading.Thread(target=handle, args=(msg,), daemon=True).start()


if __name__ == "__main__":
    main()
