#!/usr/bin/env python3
"""기존 서비스와 분리된 임시 Native PostgreSQL에서 통합 테스트."""
from contextlib import contextmanager
import json
import os
from pathlib import Path
import secrets
import shutil
import socket
import subprocess
import tempfile
import time

ROOT = Path(__file__).resolve().parents[1]


@contextmanager
def temporary_postgres(base):
    """Start a throwaway PostgreSQL under base on a free loopback port.

    Yields (url, env, probe_env): env is os.environ without PG* variables plus
    GOTOOLCHAIN=local; probe_env adds libpq variables for psql. The server is
    stopped on exit. Shared by this smoke and scripts/quality_eval.py.
    """
    password = secrets.token_hex(24)
    password_file = base / "password"
    password_file.write_text(password)
    password_file.chmod(0o600)
    # OS가 선택한 빈 포트를 사용한다. 경쟁으로 선점되면 실패하며 기존 DB에 연결하지 않는다.
    # CODEYE_TEST_POSTGRES_PORT는 포트를 정한다(같은 머신의 다른 서비스와 겹치지 않는 범위를
    # 고를 때). 이미 쓰는 포트면 bind가 실패해 시작하지 않는다.
    fixed = os.environ.get("CODEYE_TEST_POSTGRES_PORT", "").strip()
    with socket.socket() as sock:
        sock.bind(("127.0.0.1", int(fixed) if fixed else 0))
        port = sock.getsockname()[1]
    env = {key: value for key, value in os.environ.items() if not key.startswith("PG")}
    env["GOTOOLCHAIN"] = "local"
    with (base / "postgres.log").open("w+") as log:
        subprocess.run(["initdb", "-D", str(base / "data"), "-U", "codeye_test",
                        "--auth=scram-sha-256", "--pwfile", str(password_file),
                        "--no-locale", "-E", "UTF8"], env=env, stdout=log, stderr=log, check=True)
        password_file.unlink()
        process = subprocess.Popen(["postgres", "-D", str(base / "data"), "-h", "127.0.0.1",
                                    "-p", str(port), "-k", str(base)], env=env, stdout=log, stderr=log)
        try:
            url = f"postgresql://codeye_test:{password}@127.0.0.1:{port}/postgres?sslmode=disable"
            probe_env = dict(env, PGHOST="127.0.0.1", PGPORT=str(port), PGUSER="codeye_test",
                             PGPASSWORD=password, PGDATABASE="postgres", PGSSLMODE="disable", PGCONNECT_TIMEOUT="1")
            for _ in range(100):
                if process.poll() is not None:
                    raise RuntimeError("임시 PostgreSQL 시작 실패; 기존 서비스는 변경하지 않았습니다")
                result = subprocess.run(["psql", "-X", "-w", "-At", "-c", "SELECT 1"],
                                        env=probe_env, capture_output=True, timeout=2)
                if result.returncode == 0:
                    break
                time.sleep(0.1)
            else:
                raise RuntimeError("임시 PostgreSQL 준비 시간 초과")
            yield url, env, probe_env
        finally:
            process.terminate()
            try:
                process.wait(timeout=10)
            except subprocess.TimeoutExpired:
                process.kill()
                process.wait(timeout=5)


# The smokes this runner can start, in the order it runs them: option name ->
# (module under scripts/, what it checks). A new smoke gets an entry here, and
# scripts/ci_coverage.py then fails until a CI job selects it or CI_NOT_RUN
# gives the reason it is not run there.
SMOKES = {
    "web": ("browser_smoke", "real codeye serve with Playwright and Chromium"),
    "nodes": ("node_smoke", "two node identities on Linux Native; with --web also its browser checks"),
    "scheduler": ("scheduler_smoke", "controller, autoscaler and fixture agent/worker (TC-71~75)"),
    "multinode": ("multinode_smoke", "eight node identities on one host (TC-250~254)"),
    "ops-drill": ("ops_drill", "operations drill D1~D9 on its own PostgreSQL cluster (TC-255)"),
    "instance": ("instance_smoke", "codeye start/up, backup and restore; then TC-437 (exploration_smoke)"),
    "exploration": ("exploration_smoke", "TC-437 and TC-455 without --instance"),
    "web-service": ("web_service_smoke", "one service, several users over HTTP and TLS (TC-263, TC-264)"),
    "instance-model": ("instance_model_smoke", "model settings through a real OpenCode (TC-184, TC-272)"),
    "stages": ("stage_smoke", "the thirteen stages with a scripted mock model through a real OpenCode (TC-1717), then from the saved checklist (TC-1739)"),
    "stages-pull-request": ("stage_pull_request_smoke", "the thirteen stages of a pull request on a fake GitHub, with the scripted mock model through a real OpenCode (TC-1773)"),
    "pilot": ("regression_pilot", "real-model pilot; sends paid model requests"),
}

# Smokes that start Chromium. Without web/dist some of them skip their browser
# checks instead of failing, so on CI they refuse to run without a web build.
BROWSER_SMOKES = ("web", "nodes", "instance", "web-service")

# Packages whose race-enabled tests run longest (internal/worker/review 12-17
# minutes, internal/report 6-10 minutes on a CI runner). For CI each is split by
# top-level test name into parts; every other package of `go list ./...` runs in
# the REST_SHARD, so a new package is picked up without a change here.
SPLIT_PACKAGES = {
    "github.com/jihoon22-lee/CODEYE/internal/worker/review": ("review", 3),
    "github.com/jihoon22-lee/CODEYE/internal/report": ("report", 2),
}
REST_SHARD = "packages"
# Seconds a test of a split package took under -race (whole package on one
# 12-core host, 2026-12-04). They only balance the parts of partition(); a test
# not listed counts as one second, and a renamed test still runs.
SLOW_TESTS = {
    # internal/worker/review
    "TestExtendedCoverageReadsPastOrdinarySlotLimitOnRetry": 179,
    "TestPairsTaskCallBoundIsEnforced": 147,
    "TestSliceRequestSizeWorstCaseAllLanguages": 146,
    "TestPairsCeilingReachedMidway": 134,
    "TestPairsRepairsCompeteNearTheCeiling": 127,
    "TestReviewRequestSizeWorstCase": 124,
    "TestReportSlicesNotPlanned": 123,
    "TestSliceAdmissionKeepsTheCeiling": 78,
    "TestCoverageVisitsSixtySevenModulesWithoutInventingCandidateVerification": 77,
    "TestSliceSecretGating": 71,
    "TestReviewRequestSizeWorstCaseAllLanguages": 62,
    "TestInvestigateKeepsFindingsWhenProbeIsInvalid": 57,
    "TestPairsCountWriteFailure": 54,
    "TestPairsVerifySetsAsideEveryCandidate": 44,
    "TestTriageAdmissionHoldsAShareForTheHighestSeverity": 42,
    "TestPairsOnePairTimesOut": 41,
    "TestPairsVerifyWithoutCallsAndTriageRetries": 40,
    "TestPairsPlentyOfCalls": 39,
    "TestLeadFollowupLeavesTheLaterRepairs": 26,
    "TestScriptLeadsReadStatementsOfManyAnglesAndNamesInTime": 26,
    "TestLeadReadersReadEveryPrefix": 21,
    # internal/report: the first takes most of the package by itself
    "TestStoredRevisionsOpenUnderChangedRules": 199,
    "TestReadPathDoesNotReachRuleHelpers": 15,
    "TestRenderPathAppliesOnlyDeclaredRules": 15,
    "TestOutsideRulesOfStoredRevisionsArePinned": 15,
    "TestFixRequestIssueRendersHostileTextInert": 12,
}
GO_TEST = ["go", "test", "-race", "-count=1", "-timeout=25m"]


def go_shard_names():
    """Every shard of the Go race suite, in a fixed order."""
    names = [REST_SHARD]
    for prefix, parts in SPLIT_PACKAGES.values():
        names += [f"{prefix}-{part}" for part in range(1, parts + 1)]
    return names


def go_packages(env):
    out = subprocess.run(["go", "list", "./..."], cwd=ROOT, env=env, check=True,
                         capture_output=True, text=True).stdout
    return [line for line in out.splitlines() if line]


def go_tests(package, env):
    """Top-level tests, fuzz targets and examples of package as the race build sees them.

    -run selects all three kinds; benchmarks run only with -bench and are left out.
    """
    out = subprocess.run(GO_TEST[:3] + ["-list", ".", package], cwd=ROOT, env=env, check=True,
                         capture_output=True, text=True).stdout
    names = [line for line in out.splitlines()
             if line.startswith(("Test", "Fuzz", "Example")) and line.isidentifier()]
    if len(names) != len(set(names)):
        raise SystemExit(f"{package}: go test -list repeated a name")
    return sorted(names)


def partition(names, parts, weights=None):
    """Split names into parts lists of about equal weight (longest first, each to the lightest part).

    weights maps a test name to its measured seconds; a name without one counts as
    one second. Weights only balance the parts: every name lands in exactly one
    part whatever they say, and a stale or missing weight costs time, not tests.
    """
    weights = weights or {}
    bins, loads = [[] for _ in range(parts)], [0.0] * parts
    for name in sorted(names, key=lambda n: (-weights.get(n, 1.0), n)):
        lightest = min(range(parts), key=lambda i: (loads[i], len(bins[i]), i))
        bins[lightest].append(name)
        loads[lightest] += weights.get(name, 1.0)
    return [sorted(b) for b in bins]


def go_shard_plan(env, only=None):
    """Shard name -> (packages, test names or None for every test) for the whole suite.

    With only, the plan holds just that shard (and lists only its own package).
    """
    packages = go_packages(env)
    missing = sorted(set(SPLIT_PACKAGES) - set(packages))
    if missing:
        raise SystemExit(f"split package not in go list ./...: {', '.join(missing)}")
    plan = {}
    if only in (None, REST_SHARD):
        plan[REST_SHARD] = ([p for p in packages if p not in SPLIT_PACKAGES], None)
    for package, (prefix, parts) in SPLIT_PACKAGES.items():
        names = [f"{prefix}-{part}" for part in range(1, parts + 1)]
        if only is not None and only not in names:
            continue
        for name, tests in zip(names, partition(go_tests(package, env), parts, SLOW_TESTS)):
            if not tests:
                raise SystemExit(f"{name}: no tests in this part of {package}")
            if only in (None, name):
                plan[name] = ([package], tests)
    return plan


def go_shard_command(shard, env):
    if shard not in go_shard_names():
        raise SystemExit(f"unknown --go-shard {shard}; one of {', '.join(go_shard_names())}")
    packages, names = go_shard_plan(env, only=shard)[shard]
    if names is None:
        print(f"--go-shard {shard}: {len(packages)} packages, every test", flush=True)
        return GO_TEST + packages
    print(f"--go-shard {shard}: {len(names)} tests of {packages[0]}", flush=True)
    return GO_TEST + ["-run", "^(" + "|".join(names) + ")$"] + packages


def space_skip(env):
    """Why the isolated space tests did not run on this host, or None when they ran.

    go test says nothing about a skipped test in a passing package, so one test
    is asked again: it skips for the reason every other one skips for.
    """
    out = subprocess.run(["go", "test", "-count=1", "-v", "-run", "^TestThisHostOpensASpace$",
                          "./internal/worker/space"], cwd=ROOT, env=env, check=True,
                         capture_output=True, text=True).stdout
    if "--- PASS: TestThisHostOpensASpace" in out:
        return None
    return next((line.strip() for line in out.splitlines() if "no isolated space on this host" in line),
                "no isolated space test for this host")


def build_parser():
    import argparse
    parser = argparse.ArgumentParser(description="Integration tests on a throwaway Native PostgreSQL.",
                                     allow_abbrev=False)
    parser.add_argument("--smokes-only", action="store_true",
                        help="skip the Go race suite and run only the selected smokes")
    parser.add_argument("--go-shard", choices=go_shard_names(),
                        help="run only this part of the Go race suite (CI runs every part in its own job)")
    parser.add_argument("--list-go-shards", action="store_true",
                        help="print each Go shard with its packages and test names as JSON and exit")
    for name, (module, text) in SMOKES.items():
        parser.add_argument(f"--{name}", action="store_true", help=f"{text} (scripts/{module}.py)")
    return parser


def main(argv=None):
    args = build_parser().parse_args(argv)
    selected = {name for name in SMOKES if getattr(args, name.replace("-", "_"))}
    if args.list_go_shards:
        env = dict(os.environ, GOTOOLCHAIN="local")
        plan = go_shard_plan(env)
        print(json.dumps({name: {"packages": packages, "tests": names} for name, (packages, names) in plan.items()},
                         indent=2))
        return
    if args.smokes_only and args.go_shard:
        raise SystemExit("--smokes-only and --go-shard exclude each other")
    if os.environ.get("CI") and selected & set(BROWSER_SMOKES) and not (ROOT / "web/dist/index.html").is_file():
        raise SystemExit("browser smokes on CI need the web build (web/dist/index.html); "
                         "without it they would skip their browser checks")
    for tool in ("initdb", "postgres", "psql", "go"):
        if shutil.which(tool) is None:
            raise SystemExit(f"필요한 Native 개발 도구가 PATH에 없습니다: {tool}")
    with tempfile.TemporaryDirectory(prefix="codeye-db-test-") as directory:
        base = Path(directory)
        with temporary_postgres(base) as (url, env, probe_env):
            password = url.split(":", 2)[2].split("@", 1)[0]
            env["CODEYE_TEST_DATABASE_URL"] = url
            # --smokes-only: skip the Go suite to rerun only the selected smokes; the
            # final line then does not claim the storage integration tests ran.
            # --go-shard: run one part of the Go suite; the final line names it.
            go_suite = not args.smokes_only
            # Smokes that printed a SKIP line; the final line names them (a skip is not a failure).
            skipped = []
            if go_suite:
                # Cumulative deadline for each package's race-enabled test binary.
                # The review package takes 12 to 17 minutes on a CI runner when it
                # runs whole; 25 minutes leaves a slow runner room.
                command = go_shard_command(args.go_shard, env) if args.go_shard else GO_TEST + ["./..."]
                subprocess.run(command, cwd=ROOT, env=env, check=True)
                if args.go_shard in (None, REST_SHARD):
                    reason = space_skip(env)
                    print(f"격리 공간 시험: {'건너뜀: ' + reason if reason else '실행'}", flush=True)
                    if reason and os.environ.get("CODEYE_REQUIRE_SPACE") == "1":
                        raise SystemExit("this host has to open an isolated space: " + reason)
                    if reason:
                        skipped.append("격리 공간 시험 건너뜀")
            subprocess.run(["go", "build", "-o", str(base / "codeye"), "./cmd/codeye"], cwd=ROOT, env=env, check=True)
            env["CODEYE_DATABASE_URL"] = url
            for _ in range(2):
                migration = subprocess.run([str(base / "codeye"), "migrate"], cwd=ROOT,
                                           env=env, capture_output=True, timeout=65)
                assert migration.returncode == 0, "명시적 CLI migration 실패"
                assert password not in migration.stdout.decode() + migration.stderr.decode(), "credential 노출"
            result = subprocess.run([str(base / "codeye"), "doctor", "--format", "json", "--work-dir", str(base / "work")],
                                    cwd=ROOT, env=env, capture_output=True, timeout=60)
            report = json.loads(result.stdout)
            check = next(c for c in report["checks"] if c["id"] == "database")
            assert result.returncode == 0 and check["status"] == "available", "진단 상태 불일치"
            assert password not in result.stdout.decode() and password not in result.stderr.decode(), "credential 노출"
            from jsonschema import Draft202012Validator
            Draft202012Validator(json.loads((ROOT / "schemas/doctor.schema.json").read_text())).validate(report)
            if "web" in selected:
                import browser_smoke
                browser_smoke.run(base, ROOT, env)
            if "nodes" in selected:
                import node_smoke
                node_smoke.run(base, ROOT, env, browser="web" in selected)
            if "scheduler" in selected:
                import scheduler_smoke
                # A separate database keeps the node/worker observations independent of other smokes.
                subprocess.run(["psql", "-X", "-w", "-v", "ON_ERROR_STOP=1", "-c", "CREATE DATABASE scheduler_test"],
                               env=probe_env, capture_output=True, check=True, timeout=10)
                scheduler_url = url.replace("/postgres?", "/scheduler_test?")
                scheduler_env = dict(env, CODEYE_DATABASE_URL=scheduler_url, CODEYE_TEST_DATABASE_URL=scheduler_url)
                subprocess.run([str(base / "codeye"), "migrate"], cwd=base, env=scheduler_env, check=True)
                scheduler_smoke.run(base, ROOT, scheduler_env)
            if "multinode" in selected:
                import multinode_smoke
                # Its own database: node, worker and audit counts start from zero.
                subprocess.run(["psql", "-X", "-w", "-v", "ON_ERROR_STOP=1", "-c", "CREATE DATABASE multinode_test"],
                               env=probe_env, capture_output=True, check=True, timeout=10)
                multinode_url = url.replace("/postgres?", "/multinode_test?")
                multinode_env = dict(env, CODEYE_DATABASE_URL=multinode_url, CODEYE_TEST_DATABASE_URL=multinode_url)
                subprocess.run([str(base / "codeye"), "migrate"], cwd=base, env=multinode_env, check=True)
                multinode_smoke.run(base, ROOT, multinode_env)
            if "ops-drill" in selected:
                import ops_drill
                # Its own PostgreSQL cluster: the database drill stops and starts it.
                ops_drill.run(base, ROOT, env)
            if "instance" in selected:
                import instance_smoke
                instance_smoke.run(base, ROOT, env, probe_env)
                # Read-only exploration through the built agent and worker (TC-437); without a
                # real OpenCode it prints a SKIP line and does not count as passed.
                import exploration_smoke
                if not exploration_smoke.run(base, ROOT, env, probe_env):
                    skipped.append("TC-437 건너뜀: OpenCode 없음")
            elif "exploration" in selected:
                import exploration_smoke
                if not exploration_smoke.run(base, ROOT, env, probe_env):
                    skipped.append("TC-437 건너뜀: OpenCode 없음")
            if "web-service" in selected:
                import web_service_smoke
                web_service_smoke.run(base, ROOT, env)
            if "instance-model" in selected:
                import instance_model_smoke
                instance_model_smoke.run(base, ROOT, env, probe_env)
            if "stages" in selected:
                import stage_smoke
                if not stage_smoke.run(base, ROOT, env, probe_env):
                    skipped.append("TC-1717·TC-1739 건너뜀: OpenCode 2.x 없음")
            if "stages-pull-request" in selected:
                import stage_pull_request_smoke
                if not stage_pull_request_smoke.run(base, ROOT, env, probe_env):
                    skipped.append("TC-1773 건너뜀: OpenCode 2.x 없음")
            if "pilot" in selected:
                import regression_pilot
                regression_pilot.run(base, ROOT, env)
            tail = f" ({'; '.join(skipped)})" if skipped else ""
            if args.go_shard:
                print(f"PASS(--go-shard {args.go_shard}): Native PostgreSQL migration·이 부분의 저장 통합·"
                      "CLI 재적용·JSON schema·비밀값 미노출·선택한 smoke. 나머지 Go 부분은 실행하지 않음" + tail)
            elif go_suite:
                print("PASS: Native PostgreSQL migration·저장 통합·인증/query·CLI 재적용·JSON schema·비밀값 미노출" + tail)
            else:
                print("PASS(--smokes-only): migration·CLI·JSON schema·선택한 smoke. Go 저장 통합 시험은 실행하지 않음" + tail)


if __name__ == "__main__":
    main()
