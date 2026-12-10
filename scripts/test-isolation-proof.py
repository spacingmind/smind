#!/usr/bin/env python3
"""Proof that Go tests do not write to real smind worktree roots.

Captures real default and configured worktree roots before any env override,
runs Go tests with isolated SMIND_HOME/HOME and an explicit temp worktrees.root,
then compares snapshots. Fails on drift even when the test command fails/times
out. Never removes existing leaked folders.
"""

from __future__ import annotations

import argparse
import json
import os
import signal
import stat
import subprocess
import sys
import tempfile
import time
from pathlib import Path
from unittest import mock


def eprint(*args: object) -> None:
    print(*args, file=sys.stderr)


def repo_root() -> Path:
    return Path(__file__).resolve().parent.parent


def real_home() -> Path:
    return Path(os.environ.get("HOME") or Path.home()).expanduser()


def real_smind_home() -> Path:
    env = os.environ.get("SMIND_HOME")
    if env:
        return Path(env).expanduser()
    return real_home() / ".smind"


def read_configured_root(config_path: Path, home: Path, repo: Path) -> tuple[Path | None, str | None]:
    if not config_path.exists():
        return None, None
    if not config_path.is_file():
        return None, f"config is not a file: {config_path}"
    cmd = ["go", "run", "scripts/read-worktree-root.go", str(config_path)]
    try:
        proc = subprocess.run(cmd, cwd=repo, capture_output=True, text=True, timeout=30)
    except Exception as e:
        return None, f"read worktrees.root: {e}"
    if proc.returncode != 0:
        msg = (proc.stderr or proc.stdout).strip() or f"exit {proc.returncode}"
        return None, f"read worktrees.root from {config_path}: {msg}"
    raw = proc.stdout.strip()
    if not raw:
        return None, None
    value = raw
    if value == "~" or value.startswith("~/"):
        if not str(home).strip():
            return None, f"cannot expand ~ in worktrees.root: {config_path}"
        value = str(home / value[2:])
    p = Path(value).expanduser()
    if not p.is_absolute():
        return None, f"worktrees.root is not absolute: {config_path}"
    return p.resolve(strict=False), None


def add_root(roots: list[Path], seen: set[Path], p: Path | None) -> None:
    if p is None:
        return
    rp = p.expanduser().resolve(strict=False)
    if rp in seen or rp == Path(rp.anchor):
        return
    seen.add(rp)
    roots.append(rp)


def protected_roots(home: Path, explicit_smind: Path | None, repo: Path) -> tuple[list[Path], list[str]]:
    roots: list[Path] = []
    problems: list[str] = []
    seen: set[Path] = set()

    def add_smind(smind_home: Path | None) -> None:
        if smind_home is None or not str(smind_home).strip():
            return
        smind_home = smind_home.expanduser().resolve(strict=False)
        add_root(roots, seen, smind_home / "worktrees")
        cfg = smind_home / "config.yaml"
        root, err = read_configured_root(cfg, home, repo)
        if err:
            problems.append(err)
        else:
            add_root(roots, seen, root)

    actual_smind = home / ".smind" if str(home).strip() else None
    add_smind(actual_smind)
    if explicit_smind is not None:
        explicit = explicit_smind.expanduser().resolve(strict=False)
        if actual_smind is None or explicit != actual_smind.resolve(strict=False):
            add_smind(explicit)
    return roots, problems


def snapshot(root: Path) -> dict[str, dict[str, object]]:
    root = root.resolve(strict=False)
    try:
        info = root.lstat()
    except FileNotFoundError:
        return {"__exists__": {"exists": False}}
    except Exception as e:
        return {"__error__": {"error": str(e)}}
    walk_root = root
    if stat.S_ISLNK(info.st_mode):
        try:
            walk_root = root.resolve(strict=True)
            info = walk_root.stat()
        except FileNotFoundError:
            return {"__exists__": {"exists": False}}
        except Exception as e:
            return {"__error__": {"error": f"resolve symlink root: {e}"}}
    if not stat.S_ISDIR(info.st_mode):
        st = info
        return {"__exists__": {"exists": True}, ".": {"mode": st.st_mode, "size": st.st_size, "mtime_ns": st.st_mtime_ns, "is_dir": False, "is_symlink": False}}
    manifest: dict[str, dict[str, object]] = {"__exists__": {"exists": True}}
    try:
        def _raise_walk_error(err: OSError) -> None:
            raise err

        for dirpath, dirnames, filenames in os.walk(walk_root, followlinks=False, onerror=_raise_walk_error):
            dirnames.sort()
            filenames.sort()
            base = Path(dirpath)
            for name in dirnames + filenames:
                p = base / name
                rel = p.relative_to(walk_root).as_posix()
                st = p.lstat()
                manifest[rel] = {
                    "mode": st.st_mode,
                    "size": st.st_size,
                    "mtime_ns": st.st_mtime_ns,
                    "is_dir": p.is_dir() and not p.is_symlink(),
                    "is_symlink": p.is_symlink(),
                }
    except Exception as e:
        return {"__error__": {"error": str(e)}}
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


def snapshot_error(manifest: dict[str, dict[str, object]]) -> str | None:
    err = manifest.get("__error__")
    if isinstance(err, dict) and err.get("error"):
        return str(err["error"])
    return None


def compare_roots(roots: list[Path], before: dict[Path, dict[str, dict[str, object]]]) -> list[str]:
    problems: list[str] = []
    for root in roots:
        b = before[root]
        if err := snapshot_error(b):
            problems.append(f"snapshot error before run: {root}: {err}")
            continue
        after = snapshot(root)
        if err := snapshot_error(after):
            problems.append(f"snapshot error after run: {root}: {err}")
            continue
        changes = diff_manifests(b, after)
        if changes:
            problems.append(f"root changed: {root}")
            for c in changes[:50]:
                problems.append(f"  {c}")
            if len(changes) > 50:
                problems.append(f"  ... and {len(changes) - 50} more")
    return problems


def capture_go_env() -> dict[str, str]:
    env: dict[str, str] = {}
    for key in ["GOCACHE", "GOMODCACHE", "GOPATH"]:
        val = os.environ.get(key)
        if val:
            env[key] = val
            continue
        try:
            out = subprocess.check_output(["go", "env", key], text=True, timeout=30).strip()
        except Exception:
            out = ""
        if out:
            env[key] = out
    return env


def kill_process_group(proc: subprocess.Popen[bytes] | subprocess.Popen[str]) -> None:
    pid = proc.pid
    if proc.poll() is None:
        try:
            if os.name != "nt":
                os.killpg(pid, signal.SIGTERM)
            else:
                proc.terminate()
        except Exception:
            pass
        try:
            proc.wait(timeout=5)
        except Exception:
            pass
    # Clean up any stubborn children left in our own session group after grace.
    try:
        if os.name != "nt":
            os.killpg(pid, signal.SIGKILL)
        else:
            proc.kill()
    except Exception:
        pass
    try:
        proc.wait(timeout=5)
    except Exception:
        pass


def run_suite(go_args: list[str], env: dict[str, str], cwd: Path, timeout_seconds: int | None) -> int:
    cmd = ["go", "test", *go_args]
    eprint("+", " ".join(cmd))
    popen_kwargs: dict[str, object] = {"env": env, "cwd": str(cwd)}
    if os.name != "nt":
        popen_kwargs["start_new_session"] = True
    else:
        popen_kwargs["creationflags"] = subprocess.CREATE_NEW_PROCESS_GROUP  # type: ignore[attr-defined]
    proc = subprocess.Popen(cmd, **popen_kwargs)
    try:
        return proc.wait(timeout=timeout_seconds)
    except subprocess.TimeoutExpired:
        eprint(f"test-isolation proof: go test timed out after {timeout_seconds}s; terminating process group")
        kill_process_group(proc)
        return 124


def write_fake_go(bin_dir: Path, real_go: str, leak_root: Path, mode: str, sleep_seconds: int = 0) -> None:
    bin_dir.mkdir(parents=True, exist_ok=True)
    go = bin_dir / "go"
    script = f"""#!/usr/bin/env python3
import os, sys, subprocess, time, pathlib, signal
args=sys.argv[1:]
if args[:2]==['env','GOCACHE'] or args[:2]==['env','GOMODCACHE'] or args[:2]==['env','GOPATH']:
    os.execv({real_go!r}, [{real_go!r}]+args)
if args and args[0]=='run':
    os.execv({real_go!r}, [{real_go!r}]+args)
if args and args[0]=='test':
    leak=pathlib.Path({str(leak_root)!r})/'1'/'leak-from-test'
    leak.mkdir(parents=True, exist_ok=True)
    (leak/'f').write_text('x')
    if {mode!r}=='timeout':
        signal.signal(signal.SIGTERM, signal.SIG_IGN)
        time.sleep({sleep_seconds})
    sys.exit(1 if {mode!r}!='pass' else 0)
os.execv({real_go!r}, [{real_go!r}]+args)
"""
    go.write_text(script, encoding="utf-8")
    go.chmod(0o755)


def run_self_test_case(name: str, fn) -> None:
    try:
        fn()
    except Exception as e:
        raise RuntimeError(f"self-test case {name} failed: {e}") from e
    print(f"self-test ok: {name}")


def self_test() -> int:
    repo = repo_root()
    real_go = subprocess.check_output(["/usr/bin/env", "sh", "-c", "command -v go"], text=True, timeout=30).strip()
    if not real_go:
        eprint("self-test failed: go not found")
        return 1

    with tempfile.TemporaryDirectory(prefix="smind-isolation-selftest-") as td:
        td = Path(td)

        # Case 1: raw snapshot diff / metadata
        def case_snapshot_diff():
            root = td / "snap"
            root.mkdir()
            before = snapshot(root)
            leak = root / "1" / "leaked-task"
            leak.mkdir(parents=True)
            (leak / "file.txt").write_text("x", encoding="utf-8")
            changes = diff_manifests(before, snapshot(root))
            if not changes:
                raise AssertionError("mutation not detected")
        run_self_test_case("snapshot-diff", case_snapshot_diff)

        def case_unreadable_subdirectory():
            root = td / "unreadable"
            blocked = root / "blocked"
            blocked.mkdir(parents=True)
            original_scandir = os.scandir

            def scandir(path):
                if Path(path).resolve() == blocked.resolve():
                    raise PermissionError("synthetic unreadable subdirectory")
                return original_scandir(path)

            with mock.patch("os.scandir", side_effect=scandir):
                if not snapshot_error(snapshot(root)):
                    raise AssertionError("unreadable subdirectory silently ignored")
        run_self_test_case("unreadable-subdirectory-fails-closed", case_unreadable_subdirectory)

        # Case 2: root discovery - actual HOME and explicit SMIND_HOME override, configured root
        def case_root_discovery():
            home = td / "home"
            actual_smind = home / ".smind"
            explicit_smind = td / "explicit-smind"
            abs_root = td / "abs-root"
            tilde_root = home / "tilde-root"
            for p in [actual_smind / "worktrees", abs_root, tilde_root, explicit_smind / "worktrees"]:
                p.mkdir(parents=True, exist_ok=True)
            (actual_smind / "config.yaml").write_text(f"worktrees:\n  root: {abs_root}\n", encoding="utf-8")
            (explicit_smind / "config.yaml").write_text("worktrees:\n  root: ~/tilde-root\n", encoding="utf-8")
            roots, problems = protected_roots(home, explicit_smind, repo)
            if problems:
                raise AssertionError(f"unexpected problems: {problems}")
            rs = {str(r) for r in roots}
            expected = {
                str((actual_smind / "worktrees").resolve()),
                str(abs_root.resolve()),
                str((explicit_smind / "worktrees").resolve()),
                str(tilde_root.resolve()),
            }
            missing = expected - rs
            if missing:
                raise AssertionError(f"missing roots: {missing}")
        run_self_test_case("root-discovery-actual-and-override", case_root_discovery)

        # Case 3: symlink target detection
        def case_symlink():
            target = td / "sym-target"
            link = td / "sym-link"
            target.mkdir()
            try:
                link.symlink_to(target, target_is_directory=True)
            except Exception as e:
                print(f"self-test skip: symlink-target ({e})")
                return
            before = snapshot(link)
            (target / "leak").mkdir()
            (target / "leak" / "f").write_text("x", encoding="utf-8")
            changes = diff_manifests(before, snapshot(link))
            if not changes:
                raise AssertionError("symlink target mutation not detected")
        run_self_test_case("symlink-target", case_symlink)

        # Case 4: failing child preserves snapshot checks
        def case_failing_child():
            home = td / "fail-home"
            smind = home / ".smind"
            worktrees = smind / "worktrees"
            worktrees.mkdir(parents=True)
            before = {worktrees.resolve(): snapshot(worktrees)}
            fake_bin = td / "fakebin-fail"
            write_fake_go(fake_bin, real_go, worktrees, "fail")
            env = os.environ.copy()
            env["PATH"] = str(fake_bin) + os.pathsep + env.get("PATH", "")
            env.update(capture_go_env())
            env["HOME"] = str(home)
            env["USERPROFILE"] = str(home)
            env["SMIND_HOME"] = str(smind)
            rc = run_suite(["./..."], env, repo, timeout_seconds=30)
            if rc == 0:
                raise AssertionError("expected failing child")
            problems = compare_roots([worktrees.resolve()], before)
            if not problems:
                raise AssertionError("drift not detected after failing child")
        run_self_test_case("failing-child-preserves-snapshot", case_failing_child)

        # Case 5: timeout child preserves snapshot checks
        def case_timeout_child():
            home = td / "timeout-home"
            smind = home / ".smind"
            worktrees = smind / "worktrees"
            worktrees.mkdir(parents=True)
            before = {worktrees.resolve(): snapshot(worktrees)}
            fake_bin = td / "fakebin-timeout"
            write_fake_go(fake_bin, real_go, worktrees, "timeout", sleep_seconds=30)
            env = os.environ.copy()
            env["PATH"] = str(fake_bin) + os.pathsep + env.get("PATH", "")
            env.update(capture_go_env())
            env["HOME"] = str(home)
            env["USERPROFILE"] = str(home)
            env["SMIND_HOME"] = str(smind)
            rc = run_suite(["./..."], env, repo, timeout_seconds=1)
            if rc != 124:
                raise AssertionError(f"expected timeout rc 124, got {rc}")
            problems = compare_roots([worktrees.resolve()], before)
            if not problems:
                raise AssertionError("drift not detected after timeout child")
        run_self_test_case("timeout-preserves-snapshot", case_timeout_child)

        # A leader may exit on TERM while a child ignores it, or exit before
        # cleanup starts. Both cases must clean the recorded session group.
        def case_stubborn_child(leader_exits):
            if os.name == "nt":
                print("self-test skip: POSIX process-group cleanup")
                return
            pid_file = td / f"child-{leader_exits}.pid"
            child_code = (
                "import os, signal, time; from pathlib import Path; "
                "signal.signal(signal.SIGTERM, signal.SIG_IGN); "
                f"Path({str(pid_file)!r}).write_text(str(os.getpid())); "
                "time.sleep(30)"
            )
            leader_code = (
                "import subprocess, sys, time; from pathlib import Path; "
                f"subprocess.Popen([sys.executable, '-c', {child_code!r}]); "
                f"p = Path({str(pid_file)!r}); "
                "\nwhile not p.exists(): time.sleep(0.01)\n"
                + ("" if leader_exits else "time.sleep(30)")
            )
            proc = subprocess.Popen([sys.executable, "-c", leader_code], start_new_session=True)
            child_pid = None
            try:
                deadline = time.monotonic() + 5
                while not pid_file.exists() and time.monotonic() < deadline:
                    time.sleep(0.01)
                child_pid = int(pid_file.read_text())
                if leader_exits:
                    proc.wait(timeout=5)
                kill_process_group(proc)
                deadline = time.monotonic() + 5
                while time.monotonic() < deadline:
                    try:
                        os.kill(child_pid, 0)
                    except ProcessLookupError:
                        break
                    time.sleep(0.05)
                else:
                    raise AssertionError(f"stubborn child {child_pid} survived group cleanup")
            finally:
                kill_process_group(proc)
                if child_pid is not None:
                    try:
                        os.kill(child_pid, signal.SIGKILL)
                    except ProcessLookupError:
                        pass
        run_self_test_case("stubborn-child-after-leader-term", lambda: case_stubborn_child(False))
        run_self_test_case("stubborn-child-after-leader-exit", lambda: case_stubborn_child(True))

    print("self-test ok")
    return 0


def main() -> int:
    parser = argparse.ArgumentParser()
    parser.add_argument("--self-test", action="store_true", help="prove mutation detection on synthetic roots")
    parser.add_argument("--timeout-seconds", type=int, default=1800, help="timeout for the go test process group")
    parser.add_argument("--go-arg", action="append", default=[], help="extra go test arg (repeatable)")
    parser.add_argument("--packages", nargs="*", default=["./..."], help="go test packages (default: ./...)")
    args = parser.parse_args()

    if args.self_test:
        return self_test()

    repo = repo_root()
    home = real_home()
    smind_home = real_smind_home()
    roots, discovery_problems = protected_roots(home, smind_home, repo)
    eprint("protected roots (read-only snapshot):")
    for r in roots:
        eprint(" -", r)
    for p in discovery_problems:
        eprint("discovery problem:", p)

    before = {r: snapshot(r) for r in roots}
    rc = 1
    go_err: Exception | None = None
    try:
        if discovery_problems:
            rc = 1
        else:
            go_env = capture_go_env()
            with tempfile.TemporaryDirectory(prefix="smind-test-isolation-") as td:
                temp_home = Path(td) / "home"
                temp_smind = temp_home / ".smind"
                explicit_root = Path(td) / "worktrees-root"
                temp_home.mkdir(parents=True)
                temp_smind.mkdir(parents=True)
                explicit_root.mkdir(parents=True)
                (temp_smind / "config.yaml").write_text(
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

                go_args = ["-p", "2", "-timeout", "600s", *args.go_arg, *args.packages]
                try:
                    rc = run_suite(go_args, env, repo, timeout_seconds=args.timeout_seconds)
                except Exception as e:
                    go_err = e
                    rc = 1
    finally:
        problems = list(discovery_problems)
        problems.extend(compare_roots(roots, before))
        final_rc: int | None = None
        if problems:
            eprint("test-isolation proof failed:")
            for p in problems:
                eprint(p)
            if go_err is not None:
                eprint(f"go test error: {go_err}")
            final_rc = 1
        elif go_err is not None:
            eprint(f"go test error: {go_err}")
            final_rc = 1
        elif rc != 0:
            eprint(f"go test failed with exit code {rc}; protected roots unchanged")
            final_rc = rc
        else:
            print("test-isolation proof ok: protected roots unchanged")
            final_rc = 0
    return final_rc


if __name__ == "__main__":
    raise SystemExit(main())
