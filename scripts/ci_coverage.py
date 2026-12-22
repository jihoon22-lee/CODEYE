#!/usr/bin/env python3
"""The Linux CI jobs together run every test and check, each exactly once.

The Linux verification of .github/workflows/verify.yml runs as several jobs at
once. This check reads the workflow (with its matrix values filled in) and
fails when the union of what those jobs select is not the whole set:

- every shard of the Go race suite (scripts/test_postgres.py go_shard_names);
- every smoke of scripts/test_postgres.py SMOKES and every scripts/*_smoke.py;
- every scripts/test_*.py and fixtures/cleanup/test_*.py unittest file;
- the formatting, static, contract and build commands of REQUIRED_COMMANDS.

What CI does not run is listed in CI_NOT_RUN with the reason; an entry there
that CI does select is also a failure. With --go it also asks Go for the
packages and tests and checks that the shards cover each exactly once.
"""
from __future__ import annotations

import argparse
import contextlib
import fnmatch
import io
import os
from pathlib import Path
import re
import shlex
import sys

import yaml

ROOT = Path(__file__).resolve().parents[1]
WORKFLOW = ROOT / ".github/workflows/verify.yml"
sys.path.insert(0, str(Path(__file__).resolve().parent))

import test_postgres  # noqa: E402

# Unit -> reason it is not run on CI. Units are "smoke:NAME" for an option of
# scripts/test_postgres.py and "script:FILE" for a file under scripts/.
CI_NOT_RUN = {
    "smoke:ops-drill": "about 9 minutes on the development host and needs pg_ctl; run by hand (TC-255)",
    "smoke:exploration": "CI runs TC-437 through --instance; this option only runs it without --instance",
    "smoke:instance-model": "needs a real OpenCode (TC-184, TC-272)",
    "smoke:stages": "needs a real OpenCode 2.x (TC-1717, TC-1739)",
    "smoke:stages-pull-request": "needs a real OpenCode 2.x (TC-1773)",
    "smoke:pilot": "sends paid model requests",
    "script:test_opencode_policy.py": "needs an installed OpenCode CLI (TC-77)",
    "script:offline_smoke.py": "needs a built offline pack, unshare and strace; run by hand (TC-245)",
}

# Commands that one Linux job must run, exactly once over all Linux jobs.
REQUIRED_COMMANDS = (
    'test -z "$(gofmt -l cmd internal migrations)"',
    "go vet ./...",
    "python scripts/ci_coverage.py --go",
    "python scripts/validate_bundle.py",
    "python fixtures/regression/corpus.py --check",
    "go build -o bin/codeye ./cmd/codeye",
)

# --nodes runs its browser checks (TC-436, TC-473) only with --web in the same run.
SMOKE_COMPANIONS = {"nodes": "web"}

WEB_BUILD = "npm --prefix web run build"
BROWSER_INSTALL = "playwright install"
UNITTEST = re.compile(r"^python3? -m unittest discover -s (\S+) -p (\S+)(?: -v)?$")
MATRIX_REF = re.compile(r"\$\{\{\s*matrix\.([A-Za-z0-9_-]+)\s*\}\}")


def matrix_instances(job):
    """The matrix value sets of job; one empty set when it has no matrix."""
    matrix = (job.get("strategy") or {}).get("matrix")
    if not matrix:
        return [{}], []
    if not isinstance(matrix, dict):
        return [], ["matrix is not a literal mapping"]
    problems = []
    instances = [{}]
    for key, values in matrix.items():
        if key in ("include", "exclude"):
            # Their merge rules are not modelled here; a literal list per key is.
            problems.append(f"matrix {key} is not supported by this check")
            continue
        if not isinstance(values, list):
            problems.append(f"matrix.{key} is not a literal list")
            continue
        instances = [dict(base, **{key: str(value)}) for base in instances for value in values]
    return instances, problems


def command_lines(text):
    """Shell lines of a run block, with backslash continuations joined."""
    lines, current = [], ""
    for raw in text.splitlines():
        line = raw.strip()
        if line.endswith("\\"):
            current += line[:-1] + " "
            continue
        current += line
        if current and not current.startswith("#"):
            lines.append(current)
        current = ""
    return lines


def counted(line):
    """Whether line is work this check counts (and so must run unconditionally)."""
    return (line in REQUIRED_COMMANDS or "scripts/test_postgres.py" in line
            or "unittest" in line or "ci_coverage.py" in line)


def linux_jobs(workflow):
    """(label, job, [command lines]) for each instance of each Linux job."""
    out, problems = [], []
    for job_id, job in (workflow.get("jobs") or {}).items():
        if not str(job.get("runs-on", "")).startswith("ubuntu"):
            continue
        instances, matrix_problems = matrix_instances(job)
        problems += [f"{job_id}: {p}" for p in matrix_problems]
        if job.get("strategy", {}).get("matrix") and job["strategy"].get("fail-fast", True) is not False:
            problems.append(f"{job_id}: a matrix job needs fail-fast: false, or one failing part cancels the rest")
        if job.get("continue-on-error"):
            problems.append(f"{job_id}: continue-on-error turns a failure into a pass")
        if "if" in job:
            problems.append(f"{job_id}: a job condition can leave its tests unrun")
        for values in instances:
            label = job_id + "".join(f"[{k}={v}]" for k, v in sorted(values.items()))
            lines = []
            for step in job.get("steps") or []:
                if step.get("continue-on-error"):
                    problems.append(f"{label}: step {step.get('name', step.get('run', ''))!r} has continue-on-error")
                if "run" not in step:
                    continue
                text = MATRIX_REF.sub(lambda m: values.get(m.group(1), m.group(0)), str(step["run"]))
                if "${{" in text and "matrix." in text:
                    problems.append(f"{label}: unresolved matrix value in {text.strip()!r}")
                step_lines = command_lines(text)
                if "if" in step and any(counted(line) for line in step_lines):
                    problems.append(f"{label}: step {step.get('name', text.strip())!r} runs counted work under a condition")
                lines += step_lines
            out.append((label, job, lines))
    return out, problems


def parse_runner(line):
    """Parsed options of a scripts/test_postgres.py line, or an error text."""
    words = shlex.split(line)
    index = next(i for i, word in enumerate(words) if word.endswith("scripts/test_postgres.py"))
    stderr = io.StringIO()
    try:
        with contextlib.redirect_stderr(stderr):
            return test_postgres.build_parser().parse_args(words[index + 1:]), None
    except SystemExit:
        return None, stderr.getvalue().strip().splitlines()[-1] if stderr.getvalue() else "bad options"


def problems_of(workflow, script_files, cleanup_files):
    """Every way the Linux jobs of workflow miss or repeat a unit.

    script_files are the file names under scripts/, cleanup_files those under
    fixtures/cleanup/.
    """
    jobs, problems = linux_jobs(workflow)
    shards = {name: [] for name in test_postgres.go_shard_names()}
    smokes = {name: [] for name in test_postgres.SMOKES}
    script_tests = sorted(f for f in script_files if fnmatch.fnmatch(f, "test_*.py") and f != "test_postgres.py")
    cleanup_tests = sorted(f for f in cleanup_files if fnmatch.fnmatch(f, "test_*.py"))
    unittests = {("scripts", f): [] for f in script_tests}
    unittests.update({("fixtures/cleanup", f): [] for f in cleanup_tests})
    required = {command: [] for command in REQUIRED_COMMANDS}

    for label, _job, lines in jobs:
        for position, line in enumerate(lines):
            if line in required:
                required[line].append(label)
            match = UNITTEST.match(line)
            if "unittest" in line and not match:
                problems.append(f"{label}: {line!r} is not a plain 'python -m unittest discover -s DIR -p FILE' line")
            if match:
                directory, pattern = match.group(1).rstrip("/"), match.group(2).strip("'\"")
                hits = [key for key in unittests if key[0] == directory and fnmatch.fnmatch(key[1], pattern)]
                if not hits:
                    problems.append(f"{label}: {line!r} selects no known test file")
                for key in hits:
                    unittests[key].append(label)
            if "scripts/test_postgres.py" not in line:
                continue
            args, error = parse_runner(line)
            if args is None:
                problems.append(f"{label}: {line!r}: {error}")
                continue
            if args.list_go_shards:
                continue
            if not args.smokes_only:
                for name in [args.go_shard] if args.go_shard else shards:
                    shards[name].append(label)
            selected = [name for name in smokes if getattr(args, name.replace("-", "_"))]
            for name in selected:
                smokes[name].append(label)
                companion = SMOKE_COMPANIONS.get(name)
                if companion and companion not in selected:
                    problems.append(f"{label}: --{name} without --{companion} skips its browser checks")
            if set(selected) & set(test_postgres.BROWSER_SMOKES):
                before = lines[:position]
                for needed in (WEB_BUILD, BROWSER_INSTALL):
                    if not any(needed in earlier for earlier in before):
                        problems.append(f"{label}: browser smokes run before any {needed!r} step")

    def exactly_once(kind, table, allowed_absent=()):
        for name, labels in table.items():
            if name in allowed_absent:
                if labels:
                    problems.append(f"{kind} {name} is listed as not run on CI but {', '.join(labels)} runs it")
            elif not labels:
                problems.append(f"{kind} {name} is run by no Linux job")
            elif len(labels) > 1:
                problems.append(f"{kind} {name} is run more than once: {', '.join(labels)}")

    exactly_once("Go shard", shards)
    exactly_once("smoke --", smokes, {u[6:] for u in CI_NOT_RUN if u.startswith("smoke:")})
    exactly_once("unittest", {f"{d}/{f}": v for (d, f), v in unittests.items()},
                 {f"scripts/{u[7:]}" for u in CI_NOT_RUN if u.startswith("script:")})
    exactly_once("command", required)

    modules = {module for module, _ in test_postgres.SMOKES.values()}
    for name, (module, _) in test_postgres.SMOKES.items():
        if f"{module}.py" not in script_files:
            problems.append(f"smoke --{name}: scripts/{module}.py does not exist")
    for f in sorted(script_files):
        if fnmatch.fnmatch(f, "*_smoke.py") and f[:-3] not in modules and f"script:{f}" not in CI_NOT_RUN:
            problems.append(f"scripts/{f} is neither a test_postgres.py smoke nor listed in CI_NOT_RUN")
    for unit in CI_NOT_RUN:
        kind, _, name = unit.partition(":")
        if kind == "smoke" and name not in smokes or kind == "script" and name not in script_files:
            problems.append(f"CI_NOT_RUN names {unit}, which does not exist")
    return problems


def go_problems(env):
    """Shards that miss or repeat a Go package or a test of a split package."""
    problems = []
    plan = test_postgres.go_shard_plan(env)
    if list(plan) != test_postgres.go_shard_names():
        problems.append(f"shard plan {list(plan)} differs from {test_postgres.go_shard_names()}")
    seen = {}
    for shard, (packages, names) in plan.items():
        for package in packages:
            if names is None:
                seen.setdefault(package, []).append(shard)
    for package in test_postgres.SPLIT_PACKAGES:
        seen.setdefault(package, []).append("split")
        expected = test_postgres.go_tests(package, env)
        got = [name for shard, (packages, names) in plan.items() if names is not None and package in packages
               for name in names]
        if sorted(got) != expected or len(got) != len(set(got)):
            missing = sorted(set(expected) - set(got))
            repeated = sorted({n for n in got if got.count(n) > 1})
            problems.append(f"{package}: tests missing {missing[:5]}, repeated {repeated[:5]}")
    for package in test_postgres.go_packages(env):
        if len(seen.get(package, [])) != 1:
            problems.append(f"Go package {package} is in shards {seen.get(package, [])}")
    for package in set(seen) - set(test_postgres.go_packages(env)):
        problems.append(f"shard names {package}, which go list ./... does not list")
    counts = {shard: len(names) if names is not None else len(packages) for shard, (packages, names) in plan.items()}
    return problems, counts


def main(argv=None):
    parser = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    parser.add_argument("--go", action="store_true",
                        help="also list Go packages and the tests of the split packages (builds them with -race)")
    args = parser.parse_args(argv)
    workflow = yaml.safe_load(WORKFLOW.read_text())
    problems = problems_of(workflow, sorted(p.name for p in (ROOT / "scripts").iterdir() if p.is_file()),
                           sorted(p.name for p in (ROOT / "fixtures/cleanup").iterdir() if p.is_file()))
    counts = None
    if args.go:
        go_issues, counts = go_problems(dict(os.environ, GOTOOLCHAIN="local"))
        problems += go_issues
    if problems:
        for problem in problems:
            print("FAIL:", problem)
        return 1
    print(f"PASS: Linux jobs run each of {len(test_postgres.go_shard_names())} Go shards, "
          f"{len(test_postgres.SMOKES) - sum(u.startswith('smoke:') for u in CI_NOT_RUN)} smokes, "
          f"the scripts and cleanup unittest files and {len(REQUIRED_COMMANDS)} commands exactly once; "
          f"not on CI: {', '.join(sorted(CI_NOT_RUN))}")
    if counts is not None:
        print("PASS: Go shards cover every package and every test of the split packages once: "
              + ", ".join(f"{shard} {count}" for shard, count in counts.items()))
    return 0


if __name__ == "__main__":
    sys.exit(main())
