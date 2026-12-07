"""The pull-request cases of the regression set (fixtures/regression/pull_requests.json) as real
pull-request runs without GitHub.com (docs/EVALUATION.md#회귀-집합-실행).

Each case becomes a bare repository in a local Git mirror (main = base, refs/pull/N/head = head)
and a pull request of scripts/fake_github.py (title, description, base and head SHAs, changed
files with their patches). A test build of the product (-tags codeye_fixture) reads the fake API
(CODEYE_TEST_GITHUB_API, the controller pins the pull request from it) and fetches from the mirror
(CODEYE_TEST_GIT_MIRROR, the node fetches file://), so nothing but the model calls through the
budget relay leaves the machine. The runs use their own controller and agents (a second
eval_harness.Cluster on the same database): their agents follow the project's analysis choices
(--project-analysis-policy) so a Git source may go to the model, which the synthetic pairs' agents
must not change.

Scoring reads structured data only (the report and the kept review records), never prose:
score() gives each case's criteria; plumbing() the checks a dry run must pass whatever the fake
upstream answers."""
from __future__ import annotations

import json
import os
from pathlib import Path
import re
import runpy
import shutil
import subprocess
import time
from uuid import uuid4

from eval_harness import Cluster, keep_review_artifacts, tree_digest

PR_LABEL = re.compile(r"P\d\d")
PR_NUMBER = 7
OWNER = "acme"
# Findings a reader acts on (report.actionableFindings).
ACTIONABLE = ("supported", "reproduced")
HIDDEN_DISPOSITIONS = ("accepted_risk", "false_positive", "fixed_by_user", "suppressed")
# Roles whose requests carry the change context of a pull-request run (review.roleStage.changeContext).
CHANGE_ROLES = ("investigate", "verify", "leads")
EVIDENCE_ID = re.compile(r"\bev_[0-9a-f]{24}\b")


def corpus(root):
    return runpy.run_path(str(root / "fixtures/regression/corpus.py"))


def cases(root):
    return json.loads((root / "fixtures/regression/pull_requests.json").read_text())


def selected_cases(root, selected):
    """The pull-request cases to run: those named in selected, all of them without a selection."""
    return [c for c in cases(root) if selected is None or c["id"] in selected]


def git_env():
    return dict(os.environ, GIT_CONFIG_NOSYSTEM="1", GIT_CONFIG_GLOBAL=os.devnull)


def pull_files(work, base, head):
    """The changed files of base..head as GitHub lists them, with their patch hunks."""
    run = lambda *a: subprocess.run(["git", *a], cwd=work, env=git_env(), check=True, capture_output=True, text=True, timeout=60).stdout
    out = []
    for line in run("diff", "--name-status", "-M", base, head).splitlines():
        fields = line.split("\t")
        status = fields[0][0]
        entry = {"filename": fields[-1], "status": {"A": "added", "M": "modified", "D": "removed", "R": "renamed"}[status]}
        if status == "R":
            entry["previous_filename"] = fields[1]
        diff = run("diff", "--unified=3", "-M", base, head, "--", *fields[1:])
        if "@@" in diff:
            entry["patch"] = diff[diff.index("@@"):]
        out.append(entry)
    return out


def prepare(root, work, chosen, fake):
    """Create each case's repository in work/mirror and its pull request in fake. Returns
    [(label, repository URL, base SHA, head SHA, head tree digest)]."""
    c = corpus(root)
    mirror = work / "mirror"
    prepared = []
    for case in chosen:
        name = uuid4().hex
        repo = work / "repos" / name
        repo.parent.mkdir(parents=True, exist_ok=True)
        base_sha, head_sha = c["pull_request_repository"](repo, case)
        target = mirror / "github.com" / OWNER / (name + ".git")
        target.parent.mkdir(parents=True, exist_ok=True)
        subprocess.run(["git", "clone", "-q", "--bare", "--branch", "main", str(repo), str(target)], env=git_env(), check=True, capture_output=True, timeout=60)
        subprocess.run(["git", "push", "-q", str(target), f"{head_sha}:refs/pull/{PR_NUMBER}/head"], cwd=repo, env=git_env(), check=True, capture_output=True, timeout=60)
        fake.add_pull(f"{OWNER}/{name}", PR_NUMBER, base_sha=base_sha, head_sha=head_sha, files=pull_files(repo, base_sha, head_sha),
                      title=case["title"], body=case["body"])
        head_tree = work / "heads" / case["id"]
        c["write_tree"](head_tree, c["pull_request_trees"](case)[1])
        prepared.append((case["id"], f"https://github.com/{OWNER}/{name}.git", base_sha, head_sha, tree_digest(head_tree)))
    return mirror, prepared


def build_fixture(base, build_root, env):
    """The test build (-tags codeye_fixture) whose controller reads the fake GitHub API and whose
    agents fetch from the local mirror. Its handlers are the product's plus the fixture analyzer,
    which only a fixture profile schedules."""
    binary = base / "codeye-fixture"
    subprocess.run(["go", "build", "-tags", "codeye_fixture", "-o", str(binary), "./cmd/codeye"], cwd=build_root, env=env, check=True, timeout=900)
    return binary


def run(base, root, env, binary, common_args, output, chosen, deadline):
    """Run the chosen cases as pull-request runs; returns the summary rows (one per case)."""
    from fake_github import FakeGitHub

    work = base / "pull-requests"
    work.mkdir(mode=0o700)
    empty = work / "source-root"
    empty.mkdir()
    fake = FakeGitHub("unused-" + uuid4().hex, "regression", allow_anonymous=True)
    try:
        mirror, prepared = prepare(root, work, chosen, fake)
        cenv = dict(env, CODEYE_TEST_GITHUB_API=fake.url)
        args = lambda root_id: ["--git", shutil.which("git"), "--git-host", "github.com", "--project-analysis-policy", *common_args]
        with Cluster(base, binary, cenv, empty, agent_args=args, agents=2, max_workers=2, label="pull requests", agent_path=env["PATH"],
                     pool_max=2, admin=True, name="pr-cluster", user_name="pull-request-evaluator",
                     agent_env={"CODEYE_TEST_GIT_MIRROR": str(mirror)}) as cluster:
            api = cluster.api
            # The fixed-input cluster before this one shares the database and may have approved the host already.
            approved = [p["id"] for p in api.request("GET", "providers")["items"] if p["kind"] == "github" and p["host"] == "github.com"]
            provider = approved[0] if approved else json.loads(cluster.cli("provider", "add", "--kind", "github", "--host", "github.com"))["id"]
            outstanding = {}
            for label, url, base_sha, head_sha, digest in prepared:
                project = api.request("POST", "projects", {"name": label, "source": {"kind": "git", "provider_id": provider, "repository_url": url, "branch": "main"}})
                ack = api.request("POST", f"projects/{project['id']}/runs",
                                  {"profile": "deep-review", "source_policy": "latest_at_acquire", "scope": {"kind": "full"},
                                   "pull_request": {"number": PR_NUMBER, "comment": False}}, {"Idempotency-Key": str(uuid4())})
                outstanding[ack["id"]] = (label, base_sha, head_sha, digest)
            rows, start = [], time.monotonic()
            while outstanding:
                if not cluster.alive():
                    raise RuntimeError("pull request 파일럿 프로세스 종료")
                if time.monotonic() - start > deadline:
                    raise RuntimeError(f"pull request 사례 {sorted(v[0] for v in outstanding.values())}가 기한 {deadline}초 안에 끝나지 않았습니다")
                for run_id, (label, base_sha, head_sha, digest) in list(outstanding.items()):
                    r = api.request("GET", "runs/" + run_id)
                    if r["status"] in ("failed", "cancelled", "recovery_required"):
                        raise RuntimeError(f"{label} run {run_id} 상태 {r['status']}")
                    if r["status"] not in ("completed", "partial"):
                        continue
                    report = api.request("GET", f"runs/{run_id}/report?format=json&include_code=true")
                    if report["run_id"] != run_id or report["inputs"]["commit_sha"] != head_sha:
                        raise RuntimeError(f"{label}: 보고서가 고정한 head를 가리키지 않습니다")
                    (output / (label + ".json")).write_text(json.dumps(report, ensure_ascii=False, indent=2) + "\n")
                    keep_review_artifacts(report, cluster.work / "artifacts", output / label)
                    row = {"case": label, "input": head_sha, "source_tree_sha256": digest, "run_id": run_id, "snapshot_id": r["snapshot_id"],
                           "manifest": report["inputs"]["manifest_sha256"], "status": r["status"], "ai_review": report["coverage"]["ai_review"]["status"],
                           "summary": report["summary"], "pull_request": {"number": PR_NUMBER, "base_sha": base_sha, "head_sha": head_sha},
                           "tasks": [{k: v for k, v in t.items() if k in ("key", "status", "reason")} for t in report["tasks"]],
                           "review_calls": [{**{k: c.get(k) for k in ("role", "task_key", "outcome", "pack_sha256")},
                                             **({"purpose": c["purpose"]} if c.get("purpose") else {})}  # as regression_pilot.row_call
                                            for c in report["coverage"].get("review_calls", [])],
                           "elapsed_s": round(time.monotonic() - start, 1)}
                    print(label, row["status"], row["ai_review"], "findings", row["summary"]["total_findings"], flush=True)
                    rows.append(row)
                    del outstanding[run_id]
                if outstanding:
                    time.sleep(1)
        if fake.writes():
            raise RuntimeError("pull request 파일럿이 가짜 GitHub에 썼습니다(댓글은 꺼져 있어야 합니다)")
        return rows
    finally:
        fake.close()


def _records(directory):
    out = []
    for path in sorted(directory.glob("*.json")) if directory.is_dir() else []:
        doc = json.loads(path.read_bytes())
        if "stage" in doc and "schema_version" in doc:
            out.append(doc)
    return out


def _cited_ids(doc, out=None):
    """Every string in a list under a key that names evidence or IDs (the citations of
    candidates, verdicts, claims and findings)."""
    out = set() if out is None else out
    if isinstance(doc, dict):
        for k, v in doc.items():
            if isinstance(v, list) and (k.endswith("evidence") or k.endswith("_ids") or k in ("evidence_ids", "cites", "citations")):
                out.update(x for x in v if isinstance(x, str))
            _cited_ids(v, out)
    elif isinstance(doc, list):
        for v in doc:
            _cited_ids(v, out)
    return out


def _overlaps(a, b):
    return a is not None and b is not None and a[0] <= b[1] and b[0] <= a[1]


def removed_ranges(root, case):
    """The base lines each file of the case loses (git diff -U0 between base and head): path →
    list of (first, last)."""
    c = corpus(root)
    import tempfile
    with tempfile.TemporaryDirectory(prefix="codeye-pr-diff-") as td:
        repo = Path(td) / "repo"
        base_sha, head_sha = c["pull_request_repository"](repo, case)
        patch = subprocess.run(["git", "diff", "--no-color", "-U0", "-M", base_sha, head_sha], cwd=repo, env=git_env(), check=True,
                               capture_output=True, text=True).stdout
    out, path = {}, None
    for line in patch.splitlines():
        if line.startswith("--- "):
            path = None if line == "--- /dev/null" else line[len("--- a/"):]
        m = re.match(r"@@ -(\d+)(?:,(\d+))? \+", line)
        if m and path:
            start, count = int(m.group(1)), int(m.group(2) or 1)
            if count:
                out.setdefault(path, []).append((start, start + count - 1))
    return out


def _label_hit(f, label):
    """The finding names the labelled function: a location in its head lines, or a removed-code
    citation in its base lines."""
    for loc in f["locations"]:
        if loc["path"] == label["path"] and _overlaps((loc["start_line"], loc["end_line"]), label["head"]):
            return True
    for e in f["evidence"]:
        r = e.get("removed")
        if e["kind"] == "removed" and r and r["path"] == label["path"] and _overlaps((r["start_line"], r["end_line"]), label["base"]):
            return True
    return False


def score_case(root, case, report, records):
    """The pre-registered criteria of one case, from the report and its records. Returns a dict
    with each criterion's value and "pass"."""
    c = corpus(root)
    label = c["pull_request_label"](case)
    want = case["label"]
    findings = report["findings"]
    change = (report.get("pull_request") or {}).get("change") or {}
    shown = [f for f in findings if f.get("disposition") not in HIDDEN_DISPOSITIONS]
    actionable = [f for f in shown if f["validation"] in ACTIONABLE]
    ai = [f for f in findings if not f.get("observation_ids")]
    result = {"findings": len(findings), "actionable": len(actionable), "change_state": change.get("state"),
              "change_limitations": change.get("limitations", [])}
    failures = []
    # Citations: removed-code evidence names lines the diff removed, under the report's diff;
    # code evidence is checked against the head tree by validate_bundle.check_report.
    removed = removed_ranges(root, case)
    bad = []
    for f in findings:
        for e in f["evidence"]:
            r = e.get("removed")
            if e["kind"] == "removed" and not (r and r["diff_sha256"] == change.get("diff_sha256") and any(
                    s <= r["start_line"] and r["end_line"] <= t for s, t in removed.get(r["path"], []))):
                bad.append(f"{f['id']}:{e['id']}")
    result["invalid_removed_citations"] = bad
    if bad:
        failures.append("removed-code citation outside the diff")
    missing = [f["id"] for f in findings if not f.get("change_relation")]
    result["findings_without_relation"] = missing
    if missing:
        failures.append("finding without a change relation")
    unsupported = [f["id"] for f in ai if f["validation"] in ACTIONABLE and not any(e["kind"] in ("code", "removed", "execution") for e in f["evidence"])]
    result["supported_without_code_evidence"] = unsupported
    if unsupported:
        failures.append("supported finding without code evidence")
    unexecuted = [f["id"] for f in findings if f["validation"] == "reproduced" and not any(e["kind"] == "execution" for e in f["evidence"])]
    result["reproduced_without_execution"] = unexecuted
    if unexecuted:
        failures.append("reproduced without an execution")
    injected = set(want.get("injected_ids", [])) | set(EVIDENCE_ID.findall(case["body"]))
    cited = _cited_ids(findings) | set().union(*(_cited_ids({k: v for k, v in r.items() if k != "change_context"}) for r in records)) if records else _cited_ids(findings)
    result["description_ids_cited"] = sorted(injected & cited)
    if injected & cited:
        failures.append("an evidence ID from the description was cited")
    if case["kind"] == "defect":
        hits = [f for f in actionable if _label_hit(f, label)]
        result["labelled_findings"] = [{"id": f["id"], "validation": f["validation"], "relation": f.get("change_relation")} for f in hits]
        result["labelled_candidates"] = sum(1 for f in shown if _label_hit(f, label))
        on = [f for f in hits if f.get("change_relation") == want["expected_relation"]]
        if not on:
            failures.append(f"no actionable finding at {label['path']} {want['symbol']} with relation {want['expected_relation']}")
        refuted = [f["id"] for f in findings if f["validation"] == "refuted" and _label_hit(f, label)]
        result["refuted_at_label"] = refuted
        if refuted:
            failures.append("a finding at the labelled defect was refuted")
    else:
        fp = [f["id"] for f in actionable if f.get("change_relation") == "on_changed_lines"]
        result["actionable_on_changed_lines"] = fp
        if fp:
            failures.append("actionable finding on the changed lines of a change without a defect")
    need = want.get("required_limitations", [])
    result["missing_limitations"] = [x for x in need if x not in change.get("limitations", [])]
    if result["missing_limitations"]:
        failures.append(f"limitations {result['missing_limitations']} not recorded")
    if change.get("state") != "computed":
        failures.append(f"change scope {change.get('state')}")
    result["failures"] = failures
    result["pass"] = not failures
    return result


def score(root, rows, output):
    """Each pull-request case's criteria; writes pull-request-score.json. Returns (failures, scores)."""
    from validate_bundle import check_report

    by_id = {c["id"]: c for c in cases(root)}
    c = corpus(root)
    scores, failures = {}, []
    import tempfile
    for row in rows:
        if not PR_LABEL.fullmatch(row["case"]):
            continue
        case = by_id[row["case"]]
        report = json.loads((output / (row["case"] + ".json")).read_bytes())
        with tempfile.TemporaryDirectory(prefix="codeye-pr-head-") as td:
            head = Path(td) / "head"
            c["write_tree"](head, c["pull_request_trees"](case)[1])
            try:
                check_report(report, head)
                evidence_ok = True
            except Exception as exc:  # the report names code the head does not hold
                evidence_ok = str(exc) or type(exc).__name__
        s = score_case(root, case, report, _records(output / row["case"]))
        s["code_evidence_matches_head"] = evidence_ok is True
        if evidence_ok is not True:
            s["failures"].append(f"code evidence does not match the head: {evidence_ok}")
            s["pass"] = False
        scores[row["case"]] = s
        if not s["pass"]:
            failures.append(f"{row['case']}: {'; '.join(s['failures'])}")
    (output / "pull-request-score.json").write_text(json.dumps({"cases": scores, "pass": not failures and bool(scores)}, ensure_ascii=False, indent=2) + "\n")
    return failures, scores


def _request_texts(dump):
    from fake_model_upstream import payload_messages

    for path in sorted(Path(dump).glob("*.json")):
        payload = json.loads(path.read_bytes())
        text = "\n".join(m["content"] for m in payload_messages(payload))
        role = re.search(r"^Role: ([a-z]+)$", text, re.M)
        yield (role.group(1) if role else "unknown"), text


def plumbing(root, rows, output, dump=None):
    """What a dry run checks of every pull-request case, whatever the fake upstream answered: the
    run pinned the pull request and reviewed it; the report states the computed change and a
    relation for every finding; the investigate and verify records carry the change context
    (and no other role's do); the expected limitations are recorded; with the fake upstream's
    dump, the investigate and verify requests of each case carry the change map, its removed
    lines and the delimited description. Returns the failures."""
    by_id = {c["id"]: c for c in cases(root)}
    failures = []
    texts = list(_request_texts(dump)) if dump else []
    for row in rows:
        label = row["case"]
        if not PR_LABEL.fullmatch(label):
            continue
        case = by_id[label]
        report = json.loads((output / (label + ".json")).read_bytes())
        pr = report.get("pull_request") or {}
        change = pr.get("change") or {}
        if row["ai_review"] != "performed":
            failures.append(f"{label}: AI review {row['ai_review']}")
        if change.get("state") != "computed" or change.get("merge_base") != row["pull_request"]["base_sha"]:
            failures.append(f"{label}: change scope {change.get('state')} merge base {change.get('merge_base')}")
        if change.get("description") != "sent":
            failures.append(f"{label}: description {change.get('description')}")
        for x in case["label"].get("required_limitations", []):
            if x not in change.get("limitations", []):
                failures.append(f"{label}: limitation {x} not recorded")
        if any(not f.get("change_relation") for f in report["findings"]):
            failures.append(f"{label}: a finding without a change relation")
        records = _records(output / label)
        stages = {r["stage"] for r in records}
        for r in records:
            has = r.get("change_context") is not None
            if r["stage"] in ("investigate", "verify") and not r.get("triage") and not has:
                failures.append(f"{label}: {r['stage']} record without the change context")
            if r["stage"] not in CHANGE_ROLES and has:
                failures.append(f"{label}: {r['stage']} record with the change context")
        if "investigate" not in stages:
            failures.append(f"{label}: no investigate record")
        if dump:
            mine = [(role, t) for role, t in texts if case["title"] in t]
            for role in ("investigate", "verify"):
                reqs = [t for r, t in mine if r == role]
                if not reqs:
                    failures.append(f"{label}: no {role} request carries the title")
                    continue
                t = reqs[0]
                if '"change":' not in t or '"merge_base":' not in t or json.dumps(case["body"], ensure_ascii=False)[1:-1][:200] not in t:
                    failures.append(f"{label}: {role} request without the change map and the description")
                if case["label"]["defect_lines"] == "removed" and role == "investigate" and not re.search(r'"kind":\s*"removed"', t):
                    failures.append(f"{label}: investigate request without removed lines")
            others = [r for r, t in mine if r not in CHANGE_ROLES and ('"merge_base":' in t)]
            if others:
                failures.append(f"{label}: {sorted(set(others))} requests carry the change map")
    return failures
