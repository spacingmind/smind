#!/usr/bin/env python3
"""Proof that Go tests do not write to real smind worktree roots.

Captures real ~/.smind/worktrees and configured worktrees.root before any env
override, runs the Go suite with isolated SMIND_HOME/HOME and an explicit temp
worktrees.root, then compares snapshots. Fails on drift even when the test
command fails. Never removes existing leaked folders.
"""

from __future__ import annotations

import argparse
import json
import os
import shutil
import subprocess
import sys
import tempfile
from pathlib import Path


def eprint(*args: object) -> None:
    print(*args, file=sys.stderr)


def real_home() -> Path:
    return Path(os.environ.get("HOME") or Path.home()).expanduser()


def real_smind_home() -> Path:
    env = os.environ.get("SMIND_HOME")
    if env:
        return Path(env).expanduser()
    return real_home() / ".smind"


def load_configured_root(config_path: Path, home: Path) -> Path | None:
    if not config_path.is_file():
        return None
    try:
        import yaml  # type: ignore
    except Exception:
        yaml = None
    if yaml is not None:
        try:
            data = yaml.safe_load(config_path.read_text(encoding="utf-8")) or {}
        except Exception:
            return None
        root = (((data.get("worktrees") or {}).get("root")) if isinstance(data, dict) else None)
    else:
        # Minimal fallback parser for worktrees.root only; no secrets printed.
        root = None
        in_worktrees = False
        for raw in config_path.read_text(encoding="utf-8", errors="replace").splitlines():
            line = raw.rstrip("\n")
            if not line.strip() or line.lstrip().startswith("#"):
                continue
            if re.match(r"^worktrees:\s*$", line):
                in_worktrees = True
                continue
            if in_worktrees and re.match(r"^\S", line):
                in_worktrees = False
            if in_worktrees:
                m = re.match(r"^\s+root:\s*(.+?)\s*$", line)
                if m:
                    root = m.group(1).strip().strip('"').strip("'")
                    break
    if not isinstance(root, str) or not root.strip():
        return None
    value = root.strip()
    if value == "~" or value.startswith("~/"):
        value = str(home / value[2:])
    p = Path(value).expanduser()
    if not p.is_absolute():
        return None
    return p.resolve(strict=False)


def snapshot(root: Path) -> dict[str, dict[str, object]]:
    root = root.resolve(strict=False)
    if not root.exists():
        return {"__exists__": {"exists": False}}
    manifest: dict[str, dict[str, object]] = {"__exists__": {"exists": True}}
    for dirpath, dirnames, filenames in os.walk(root, followlinks=False):
        dirnames.sort()
        filenames.sort()
        base = Path(dirpath)
        for name in dirnames + filenames:
            p = base / name
            rel = p.relative_to(root).as_posix()
            try:
                st = p.lstat()
            except FileNotFoundError:
                manifest[rel] = {"missing": True}
                continue
            manifest[rel] = {
                "mode": st.st_mode,
                "size": st.st_size,
                "mtime_ns": st.st_mtime_ns,
                "is_dir": p.is_dir() and not p.is_symlink(),
                "is_symlink": p.is_symlink(),
            }
    return manifest


def diff_manifests(before: dict[str, dict[str, object]], after: dict[str, dict[str, object]]) -> list[str]:
    changes: list[str] = []
    keys = sorted(set(before) | set(after))
    for k in keys:
        if k not in before:
            changes.append(f"+ {k}")
        elif k not in after:
            changes.append(f"- {k}")
        elif before[k] != after[k]:
            changes.append(f"~ {k}")
    return changes


def capture_go_env() -> dict[str, str]:
    env = {}
    for key in ["GOCACHE", "GOMODCACHE", "GOPATH"]:
        val = os.environ.get(key)
        if val:
            env[key] = val
            continue
        try:
            out = subprocess.check_output(["go", "env", key], text=True).strip()
        except Exception:
            out = ""
        if out:
            env[key] = out
    return env


def protected_roots(home: Path, smind_home: Path) -> list[Path]:
    roots = []
    seen: set[Path] = set()

    def add(p: Path | None) -> None:
        if p is None:
            return
        rp = p.expanduser().resolve(strict=False)
        if rp in seen:
            return
        seen.add(rp)
        roots.append(rp)

    add(smind_home / "worktrees")
    add(load_configured_root(smind_home / "config.yaml", home))
    return roots


def run_suite(go_args: list[str], env: dict[str, str]) -> int:
    cmd = ["go", "test", *go_args]
    eprint("+", " ".join(cmd))
    proc = subprocess.run(cmd, env=env)
    return proc.returncode


def compare_roots(roots: list[Path], before: dict[Path, dict[str, dict[str, object]]]) -> list[str]:
    problems: list[str] = []
    for root in roots:
        after = snapshot(root)
        changes = diff_manifests(before[root], after)
        if changes:
            problems.append(f"root changed: {root}")
            for c in changes[:50]:
                problems.append(f"  {c}")
            if len(changes) > 50:
                problems.append(f"  ... and {len(changes) - 50} more")
    return problems


def self_test() -> int:
    with tempfile.TemporaryDirectory(prefix="smind-isolation-selftest-") as td:
        root = Path(td) / "worktrees"
        root.mkdir(parents=True)
        before = snapshot(root)
        leak = root / "1" / "leaked-task"
        leak.mkdir(parents=True)
        (leak / "file.txt").write_text("x", encoding="utf-8")
        changes = diff_manifests(before, snapshot(root))
        if not changes:
            eprint("self-test failed: mutation not detected")
            return 1
        print("self-test ok: mutation detected")
        for c in changes:
            print(" ", c)
    return 0


def main() -> int:
    parser = argparse.ArgumentParser()
    parser.add_argument("--self-test", action="store_true", help="prove mutation detection on synthetic roots")
    parser.add_argument("--go-arg", action="append", default=[], help="extra go test arg (repeatable)")
    parser.add_argument("--packages", nargs="*", default=["./..."], help="go test packages (default: ./...)")
    args = parser.parse_args()

    if args.self_test:
        return self_test()

    home = real_home()
    smind_home = real_smind_home()
    roots = protected_roots(home, smind_home)
    eprint("protected roots (read-only snapshot):")
    for r in roots:
        eprint(" -", r)

    before = {r: snapshot(r) for r in roots}

    go_env = capture_go_env()
    with tempfile.TemporaryDirectory(prefix="smind-test-isolation-") as td:
        temp_home = Path(td) / "home"
        temp_smind = temp_home / ".smind"
        explicit_root = Path(td) / "worktrees-root"
        temp_home.mkdir(parents=True)
        temp_smind.mkdir(parents=True)
        explicit_root.mkdir(parents=True)
        config_path = temp_smind / "config.yaml"
        config_path.write_text(
            "worktrees:\n  root: " + json.dumps(str(explicit_root)) + "\n",
            encoding="utf-8",
        )

        env = os.environ.copy()
        env.update(go_env)
        env["HOME"] = str(temp_home)
        env["USERPROFILE"] = str(temp_home)
        env["XDG_CONFIG_HOME"] = str(temp_home / ".config")
        env["XDG_DATA_HOME"] = str(temp_home / ".local" / "share")
        env["SMIND_HOME"] = str(temp_smind)
        if "TMPDIR" not in env and Path("/Volumes/SN7100/Coding/.local/tmp").is_dir():
            env["TMPDIR"] = "/Volumes/SN7100/Coding/.local/tmp"

        go_args = ["-p", "2", "-timeout", "600s", *args.go_arg, *args.packages]
        rc = run_suite(go_args, env)

    problems = compare_roots(roots, before)
    if problems:
        eprint("test-isolation proof failed:")
        for p in problems:
            eprint(p)
        return 1
    if rc != 0:
        eprint(f"go test failed with exit code {rc}; protected roots unchanged")
        return rc
    print("test-isolation proof ok: protected roots unchanged")
    return 0


if __name__ == "__main__":
    import re  # used by fallback parser

    raise SystemExit(main())
