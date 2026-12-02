#!/usr/bin/env python3
"""A tiny ACP agent: two text chunks, then end_turn.

Python 3 standard library only. No network, no model, no packages.
Newline-delimited JSON-RPC 2.0 on stdin/stdout (one object per line).
"""

import json
import sys

SESSION = "hello-session-1"
CHUNKS = ("Hello, ", "world!")


def send(obj):
    sys.stdout.buffer.write(json.dumps(obj, separators=(",", ":")).encode() + b"\n")
    sys.stdout.buffer.flush()


def result(msg_id, value):
    send({"jsonrpc": "2.0", "id": msg_id, "result": value})


def main():
    for line in sys.stdin:
        line = line.strip()
        if not line:
            continue
        try:
            msg = json.loads(line)
        except json.JSONDecodeError:
            continue
        method = msg.get("method") or ""
        if "id" not in msg:
            continue
        msg_id = msg["id"]
        if method == "initialize":
            result(msg_id, {"protocolVersion": 1, "agentCapabilities": {}})
        elif method == "session/new":
            result(
                msg_id,
                {
                    "sessionId": SESSION,
                    "modes": {
                        "currentModeId": "ask",
                        "availableModes": [
                            {"id": "ask", "name": "Ask"},
                            {"id": "code", "name": "Code"},
                        ],
                    },
                },
            )
        elif method == "session/prompt":
            for text in CHUNKS:
                send(
                    {
                        "jsonrpc": "2.0",
                        "method": "session/update",
                        "params": {
                            "sessionId": SESSION,
                            "update": {
                                "sessionUpdate": "agent_message_chunk",
                                "content": {"type": "text", "text": text},
                            },
                        },
                    }
                )
            result(msg_id, {"stopReason": "end_turn"})
        elif method:
            # session/set_mode and any other request must answer, or the
            # client waits forever.
            result(msg_id, {})


if __name__ == "__main__":
    main()
