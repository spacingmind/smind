#!/usr/bin/env python3
"""board-sync: keep a GitHub Project board in step with pull requests.

The rule (planMoves) is plain data in, plain data out:
  - an issue that an open pull request closes ("Fixes #N", "Closes #N",
    "Resolves #N" in its title or body) moves to the In Progress status;
  - a closed issue moves to the Done status.

sync reads the repository and writes the Project through the GitHub API with
the token you set. It never calls smind (the manifest asks for no
capability). Every move it makes is logged to stderr and appended to
audit.jsonl in the plugin's data directory.

Protocol: LSP-framed JSON-RPC 2.0 on stdin/stdout.
"""
import json
import os
import re
import sys
import threading
import time
import urllib.request

settings = {}
data_dir = ""
_send_lock = threading.Lock()

CLOSES = re.compile(r"\b(?:close[sd]?|fix(?:e[sd])?|resolve[sd]?)\s*:?\s+#(\d+)\b", re.IGNORECASE)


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


def plan_moves(params):
    params = params or {}
    in_progress = settings.get("inProgress") or "In Progress"
    done = settings.get("done") or "Done"
    moves = {}
    for issue in params.get("issues") or []:
        if "pull_request" in issue:
            continue  # the issues API lists pull requests too
        if (issue.get("state") or "").lower() == "closed":
            moves[int(issue["number"])] = {"issue": int(issue["number"]), "status": done, "reason": "issue closed"}
    for pull in params.get("pulls") or []:
        if (pull.get("state") or "").lower() != "open":
            continue
        text = "%s\n%s" % (pull.get("title") or "", pull.get("body") or "")
        for m in CLOSES.finditer(text):
            n = int(m.group(1))
            if n not in moves:
                moves[n] = {"issue": n, "status": in_progress, "reason": "open pull request #%s closes it" % pull.get("number")}
    return {"moves": [moves[k] for k in sorted(moves)]}


def gh(method, path, body=None):
    token = settings.get("token")
    if not token:
        raise RuntimeError("set the token setting first")
    data = json.dumps(body).encode("utf-8") if body is not None else None
    req = urllib.request.Request("https://api.github.com" + path, data=data, method=method, headers={
        "Accept": "application/vnd.github+json",
        "Authorization": "Bearer " + token,
        "User-Agent": "smind-board-sync",
        "Content-Type": "application/json",
    })
    with urllib.request.urlopen(req, timeout=20) as resp:
        out = json.loads(resp.read().decode("utf-8") or "null")
    if isinstance(out, dict) and out.get("errors"):
        raise RuntimeError("GitHub: %s" % out["errors"][0].get("message"))
    return out


def graphql(query, variables):
    return gh("POST", "/graphql", {"query": query, "variables": variables})["data"]


def audit(entry):
    entry = dict(entry, at=time.strftime("%Y-%m-%dT%H:%M:%SZ", time.gmtime()))
    log("move: %s" % json.dumps(entry))
    if data_dir:
        with open(os.path.join(data_dir, "audit.jsonl"), "a", encoding="utf-8") as f:
            f.write(json.dumps(entry) + "\n")


def project_status_field(owner, number):
    field = 'projectV2(number:$number){id field(name:"Status"){... on ProjectV2SingleSelectField{id options{id name}}}}'
    for kind in ("organization", "user"):
        q = "query($owner:String!,$number:Int!){%s(login:$owner){%s}}" % (kind, field)
        try:
            data = graphql(q, {"owner": owner, "number": number})
        except RuntimeError:
            continue  # the owner is the other kind
        p = ((data or {}).get(kind) or {}).get("projectV2")
        if p and p.get("field"):
            return p["id"], p["field"]["id"], {o["name"]: o["id"] for o in p["field"]["options"]}
    raise RuntimeError("project %s/%s or its Status field was not found" % (owner, number))


def project_item(repo_owner, repo_name, issue, project_id):
    q = """query($o:String!,$n:String!,$i:Int!){repository(owner:$o,name:$n){issue(number:$i){projectItems(first:50){nodes{id project{id}}}}}}"""
    data = graphql(q, {"o": repo_owner, "n": repo_name, "i": issue})
    nodes = ((((data or {}).get("repository") or {}).get("issue") or {}).get("projectItems") or {}).get("nodes") or []
    for node in nodes:
        if (node.get("project") or {}).get("id") == project_id:
            return node["id"]
    return None


def sync(params):
    params = params or {}
    repo = (settings.get("repo") or "").strip()
    number = int(settings.get("project") or 0)
    if "/" not in repo or number <= 0:
        return {"moves": [], "applied": 0, "skipped": "set repo and project first"}
    owner, name = repo.split("/", 1)
    pulls = gh("GET", "/repos/%s/pulls?state=open&per_page=100" % repo)
    issues = gh("GET", "/repos/%s/issues?state=closed&sort=updated&direction=desc&per_page=50" % repo)
    plan = plan_moves({"issues": issues, "pulls": pulls})
    if params.get("dryRun"):
        return dict(plan, applied=0, dryRun=True)
    project_id, field_id, options = project_status_field(settings.get("projectOwner") or owner, number)
    applied = 0
    for move in plan["moves"]:
        option = options.get(move["status"])
        item = project_item(owner, name, move["issue"], project_id)
        if not option or not item:
            move["skipped"] = "no such status" if not option else "issue is not on the project"
            continue
        graphql("""mutation($p:ID!,$i:ID!,$f:ID!,$o:String!){updateProjectV2ItemFieldValue(input:{projectId:$p,itemId:$i,fieldId:$f,value:{singleSelectOptionId:$o}}){projectV2Item{id}}}""",
                {"p": project_id, "i": item, "f": field_id, "o": option})
        audit({"repo": repo, "issue": move["issue"], "status": move["status"], "reason": move["reason"]})
        applied += 1
    return dict(plan, applied=applied)


def poller(stop):
    while True:
        seconds = float(settings.get("pollSeconds") or 0)
        if seconds <= 0 or stop.wait(max(seconds, 60)):
            return
        try:
            sync({})
        except Exception as err:  # noqa: BLE001 - a poll failure is only logged
            log("sync failed: %s" % err)


def handle(msg):
    method, mid = msg.get("method"), msg.get("id")
    try:
        if method == "rpc.planMoves":
            send({"jsonrpc": "2.0", "id": mid, "result": plan_moves(msg.get("params"))})
        elif method == "rpc.sync":
            send({"jsonrpc": "2.0", "id": mid, "result": sync(msg.get("params"))})
        elif mid is not None:
            send({"jsonrpc": "2.0", "id": mid, "error": {"code": -32601, "message": "method not found: %s" % method}})
    except Exception as err:  # noqa: BLE001
        if mid is not None:
            send({"jsonrpc": "2.0", "id": mid, "error": {"code": -32603, "message": str(err)}})


def main():
    global settings, data_dir
    stop = threading.Event()
    while True:
        msg = read_message()
        if msg is None:
            stop.set()
            return
        method = msg.get("method")
        if method == "plugin.initialize":
            p = msg.get("params") or {}
            settings, data_dir = p.get("settings") or {}, p.get("dataDir") or ""
            log("board-sync ready: repo=%r project=%r" % (settings.get("repo"), settings.get("project")))
            send({"jsonrpc": "2.0", "id": msg.get("id"), "result": {}})
            threading.Thread(target=poller, args=(stop,), daemon=True).start()
        elif method == "plugin.shutdown":
            stop.set()
            return
        elif method:
            threading.Thread(target=handle, args=(msg,), daemon=True).start()


if __name__ == "__main__":
    main()
