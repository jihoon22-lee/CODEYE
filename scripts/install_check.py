#!/usr/bin/env python3
"""Install check of the release pack with its bundled PostgreSQL (TC-1043, TC-1044).

  install_check.py pin-status --arch amd64|arm64      prints the pin state as JSON
  install_check.py fetch --arch ARCH --out DIR        downloads the pinned published bundle (gh) and checks its SHA-256
  install_check.py verify DIR                         judges what install_check_inner.sh recorded

.github/workflows/install.yml builds the pack with the published bundle and
runs install_check_inner.sh in clean distribution containers without network
and as an unprivileged user; `verify` then checks the recorded files:

- no PostgreSQL program was on PATH;
- SHA256SUMS of the unpacked pack is intact;
- the first `up` initialized a PostgreSQL 17 cluster and `status --format json`
  shows it running with source `bundled`, a bin_dir ending in postgres/bin;
- `stop` succeeded and the database then reads `stopped`;
- the second `up` did not initialize again, kept the same data directory file
  (inode and time of PG_VERSION) and shows `bundled` again; the last `stop`
  succeeded;
- with a second pack (upgrade_expected): `codeye upgrade --dry-run` of the
  second pack planned without a failed check, `codeye upgrade` upgraded from
  the first pack's executable to the second's with a backup made by the first,
  the service then runs the second pack's executable on its own bundled
  PostgreSQL with no process left in the first pack's directory, a second
  `codeye upgrade` finds nothing to upgrade (exit 3), and `stop`, `up`, `stop`
  still work.

Stdlib only.
"""
from __future__ import annotations

import argparse
import hashlib
import json
import subprocess
import sys
from pathlib import Path

PIN = Path(__file__).resolve().parent / "postgres_bundle.json"
WANT_MAJOR = "17"


def pin_state(arch: str, pin_path: Path = PIN) -> dict:
    """published=False (with the reason) until the pin names a SHA-256 and a release."""
    pin = json.loads(pin_path.read_text(encoding="utf-8"))
    entry = pin.get("bundles", {}).get(f"linux-{arch}") or {}
    sha = entry.get("sha256")
    if not sha or not entry.get("release"):
        return {"published": False, "arch": arch, "reason": f"{pin_path.name} pins no published bundle for linux-{arch}"}
    return {"published": True, "arch": arch, "release": entry["release"], "file": entry["file"], "sha256": sha}


def read(directory: Path, name: str) -> str | None:
    p = directory / name
    return p.read_text(encoding="utf-8", errors="replace") if p.is_file() else None


def status_problems(label: str, text: str | None, want: str) -> list[str]:
    """want: "running" or "stopped". A running database must be the bundled PostgreSQL 17."""
    if text is None:
        return [f"{label}: no status recorded"]
    try:
        db = json.loads(text)["database"]
    except (ValueError, KeyError, TypeError):
        return [f"{label}: status is not the expected JSON"]
    problems = []
    if db.get("mode") != "managed":
        problems.append(f"{label}: database mode is {db.get('mode')!r}, not managed")
    if db.get("postgres") != want:
        problems.append(f"{label}: database is {db.get('postgres')!r}, expected {want!r} ({db.get('error', '')})".rstrip(" ()"))
    if want == "running":
        if not str(db.get("version", "")).startswith(WANT_MAJOR + "."):
            problems.append(f"{label}: PostgreSQL version {db.get('version')!r}, expected {WANT_MAJOR}")
        if db.get("source") != "bundled":
            problems.append(f"{label}: source is {db.get('source')!r}, expected 'bundled'")
        if not str(db.get("bin_dir", "")).endswith("/postgres/bin"):
            problems.append(f"{label}: bin_dir {db.get('bin_dir')!r} is not the pack's postgres/bin")
    return problems


def verify(directory: Path) -> list[str]:
    problems: list[str] = []
    raw = read(directory, "path_programs.txt")
    on_path = ["(not recorded)"] if raw is None else raw.split()
    if on_path:
        problems.append(f"PostgreSQL programs were on PATH, the image is not clean: {' '.join(on_path)}")
    if (read(directory, "sums.code") or "").strip() != "0":
        problems.append("sha256sum -c SHA256SUMS of the unpacked pack failed")
    for step in ("up1", "stop1", "up2", "stop2"):
        code = (read(directory, f"{step}.code") or "missing").strip()
        if code != "0":
            tail = (read(directory, f"{step}.err") or "").strip().splitlines()[-5:]
            problems.append(f"{step} exited {code}" + (": " + " | ".join(tail) if tail else ""))
    # up writes its notices to standard output or standard error depending on
    # the caller's streams, so both recorded files are read.
    up1 = (read(directory, "up1.out") or "") + (read(directory, "up1.err") or "")
    up2 = (read(directory, "up2.out") or "") + (read(directory, "up2.err") or "")
    if f"initialized a PostgreSQL {WANT_MAJOR}." not in up1:
        problems.append(f"the first up did not report initializing a PostgreSQL {WANT_MAJOR} cluster")
    if "initialized a PostgreSQL" in up2:
        problems.append("the second up initialized a cluster again instead of reusing the data")
    problems += status_problems("status after up", read(directory, "status1.json"), "running")
    problems += status_problems("status after stop", read(directory, "status_stopped.json"), "stopped")
    problems += status_problems("status after second up", read(directory, "status2.json"), "running")
    d1, d2 = (read(directory, "data1.txt") or "").strip(), (read(directory, "data2.txt") or "").strip()
    if not d1 or d1 != d2:
        problems.append(f"the data directory was not reused (PG_VERSION before {d1!r}, after {d2!r})")
    if (directory / "upgrade_expected").is_file():
        problems += upgrade_problems(directory)
    return problems


def step_code(directory: Path, step: str) -> str:
    return (read(directory, f"{step}.code") or "missing").strip()


def upgrade_problems(directory: Path) -> list[str]:
    """The upgrade to the second pack (codeye upgrade, A137)."""
    problems: list[str] = []
    for step, want in (("up3", "0"), ("upgrade_dry", "0"), ("upgrade", "0"), ("upgrade_again", "3"), ("stop3", "0"), ("up4", "0"), ("stop4", "0")):
        code = step_code(directory, step)
        if code != want:
            tail = (read(directory, f"{step}.err") or "").strip().splitlines()[-5:]
            problems.append(f"{step} exited {code}, expected {want}" + (": " + " | ".join(tail) if tail else ""))

    def result(step: str) -> dict:
        try:
            return json.loads(read(directory, f"{step}.out") or "")
        except ValueError:
            problems.append(f"{step}: the output is not JSON")
            return {}

    dry, done, again = result("upgrade_dry"), result("upgrade"), result("upgrade_again")
    if dry and (dry.get("outcome") != "planned" or any(s.get("result") == "failed" for s in dry.get("steps", []))):
        problems.append(f"the dry run did not plan cleanly: {dry.get('outcome')!r}")
    new_exe = ""
    if done:
        failed = [s.get("name") for s in done.get("steps", []) if s.get("result") == "failed"]
        if done.get("outcome") != "upgraded" or failed:
            problems.append(f"the upgrade was {done.get('outcome')!r} (failed steps: {failed})")
        old_exe, new_exe = done.get("from", {}).get("executable", ""), done.get("to", {}).get("executable", "")
        if "/next/" in old_exe or "/next/" not in new_exe:
            problems.append(f"the upgrade went from {old_exe!r} to {new_exe!r}, not from the first pack to the second")
        if (done.get("backup") or {}).get("made_with") != "previous":
            problems.append("the backup was not made with the previous executable")
        bin_dir = (done.get("database") or {}).get("bin_dir", "")
        if not new_exe or not bin_dir.startswith(new_exe.rsplit("/", 1)[0] + "/postgres/"):
            problems.append(f"after the upgrade PostgreSQL runs from {bin_dir!r}, not the second pack")
        if done.get("old_release_in_use"):
            problems.append(f"processes still run from the first pack: {done['old_release_in_use']}")
    if again and again.get("outcome") != "nothing_to_upgrade":
        problems.append(f"a second upgrade was {again.get('outcome')!r}, not nothing_to_upgrade")
    for label, name, want in (("status after the upgrade", "status_upgraded.json", "running"), ("status after the stop", "status_stopped3.json", "stopped"),
                              ("status after up with the upgraded pack", "status4.json", "running")):
        problems += status_problems(label, read(directory, name), want)
        if want == "running" and new_exe:
            try:
                procs = json.loads(read(directory, name) or "").get("processes", [])
            except ValueError:
                procs = []
            exes = sorted({p.get("executable") for p in procs})
            if exes != [new_exe]:
                problems.append(f"{label}: the processes run {exes}, not {new_exe}")
    return problems


def fetch(arch: str, out: Path) -> Path:
    state = pin_state(arch)
    if not state["published"]:
        raise SystemExit(f"bundle not published: {state['reason']}")
    out.mkdir(parents=True, exist_ok=True)
    subprocess.run(["gh", "release", "download", state["release"], "--pattern", state["file"], "--dir", str(out), "--clobber"], check=True)
    path = out / state["file"]
    digest = hashlib.sha256(path.read_bytes()).hexdigest()
    if digest != state["sha256"]:
        path.unlink()
        raise SystemExit(f"{state['file']}: SHA-256 {digest} is not the pinned {state['sha256']}")
    return path


def main(argv=None) -> int:
    parser = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    sub = parser.add_subparsers(dest="cmd", required=True)
    p = sub.add_parser("pin-status")
    p.add_argument("--arch", required=True, choices=["amd64", "arm64"])
    f = sub.add_parser("fetch")
    f.add_argument("--arch", required=True, choices=["amd64", "arm64"])
    f.add_argument("--out", type=Path, required=True)
    v = sub.add_parser("verify")
    v.add_argument("directory", type=Path)
    args = parser.parse_args(argv)
    if args.cmd == "pin-status":
        print(json.dumps(pin_state(args.arch)))
        return 0
    if args.cmd == "fetch":
        print(fetch(args.arch, args.out))
        return 0
    problems = verify(args.directory)
    for line in problems:
        print(f"FAIL {line}", file=sys.stderr)
    if not problems:
        print("install check passed")
    return 1 if problems else 0


if __name__ == "__main__":
    sys.exit(main())
