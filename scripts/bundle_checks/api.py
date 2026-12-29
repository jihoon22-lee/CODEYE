"""Stage vocabulary, schedule, comparison, OpenAPI and doctor checks."""

from __future__ import annotations

import copy
import json
from pathlib import Path
import re
from urllib.parse import unquote, urldefrag

from .phases import PHASES

try:
    from jsonschema import Draft202012Validator, FormatChecker
except ImportError as exc:
    raise SystemExit("Install the approved packages in scripts/requirements.txt: " + str(exc))

from .common import ROOT, ensure, expect_invalid, json_file, within_root, yaml_file


SERVER_STAGES = ("source", "report")


def stage_vocabulary() -> tuple[list[str], list[str], list[str]]:
    """Task stage keys in domain.TaskStages order, the migration 0027 CHECK
    values, and the progress.State values (docs/ARCHITECTURE.md#표시-단계와-task-단계)."""
    go = (ROOT / "internal/domain/stage.go").read_text(encoding="utf-8")
    consts = dict(re.findall(r'^\s*(Stage\w+)\s+Stage\s*=\s*"([a-z_]+)"', go, re.M))
    listed = re.search(r"var TaskStages = \[\]Stage\{([^}]*)\}", go)
    ensure(bool(consts) and listed is not None, "domain stage constants not found")
    order = [consts[name.strip()] for name in listed.group(1).split(",") if name.strip()]
    ensure(sorted(order) == sorted(consts.values()) and len(order) == len(set(order)), "TaskStages must list every stage once")
    migrations = sorted((ROOT / "migrations/sql").glob("0027_*.sql"))
    ensure(len(migrations) == 1, "Missing migration 0027")
    check = re.search(r"stage IN \(([^)]*)\)", migrations[0].read_text(encoding="utf-8"))
    ensure(check is not None, "Migration 0027 has no stage CHECK")
    stored = re.findall(r"'([a-z_]+)'", check.group(1))
    progress = (ROOT / "internal/progress/progress.go").read_text(encoding="utf-8")
    states = re.findall(r'^\s*\w+\s+State\s*=\s*"([a-z_]+)"', progress, re.M)
    return order, stored, states


def review_stage_order() -> list[str]:
    """The stages of a run that is not analysed stage by stage, in
    domain.ReviewStages order."""
    go = (ROOT / "internal/domain/stage.go").read_text(encoding="utf-8")
    consts = dict(re.findall(r'^\s*(Stage\w+)\s+Stage\s*=\s*"([a-z_]+)"', go, re.M))
    listed = re.search(r"var ReviewStages = \[\]Stage\{([^}]*)\}", go)
    ensure(listed is not None, "domain.ReviewStages not found")
    order = [consts[name.strip()] for name in listed.group(1).split(",") if name.strip()]
    ensure(len(order) == len(set(order)), "ReviewStages repeats a stage")
    return order


def check_stage_enums(api: dict, order: list[str], stored: list[str], states: list[str]) -> None:
    """The OpenAPI stage vocabulary equals the Go domain, the 0027 CHECK and
    the progress states; StageKey is source, task stages in order, report."""
    ensure(sorted(api["TaskStage"]["enum"]) == sorted(order), "Stage enum mismatch: OpenAPI/domain")
    ensure(sorted(stored) == sorted(order), "Stage enum mismatch: migration 0027/domain")
    ensure(api["StageKey"]["enum"] == [SERVER_STAGES[0], *order, SERVER_STAGES[1]], "StageKey enum/order mismatch")
    ensure(sorted(api["StageState"]["enum"]) == sorted(states) and len(states) == len(set(states)), "Stage state enum mismatch: OpenAPI/progress")
    ensure(api["StageDetail"]["enum"] == ["recorded", "not_recorded"], "Stage detail enum mismatch")


def check_stage_records(api: dict) -> None:
    """The states a stage's record can end in are the ones of the result
    schema of the analysis guide, in OpenAPI and in what a node may send."""
    schema = json_file(ROOT / "schemas/analysis-result.schema.json")
    states = [stage["properties"]["status"]["enum"] for stage in schema["properties"]["stages"]["properties"].values()]
    go = (ROOT / "internal/nodeproto/nodeproto.go").read_text(encoding="utf-8")
    sent = re.search(r"func ValidRecordStatus\(s string\) bool \{\n\tswitch s \{\n\tcase ([^:]*):", go)
    ensure(sent is not None and len({tuple(s) for s in states}) == 1, "Stage record states not found")
    ensure(states[0] == api["StageRecordStatus"]["enum"] == re.findall(r'"([a-z_]+)"', sent.group(1)), "Stage record state mismatch: result schema/OpenAPI/nodeproto")


def check_stages(detail, stages: list, order: list[str]) -> None:
    """Cross-field rules of a stage list (project activity or run progress)."""
    if detail != "recorded":
        ensure(stages == [], "Unrecorded run lists stages")
        return
    keys = [s["key"] for s in stages]
    # A run analysed stage by stage lists every analysis stage and ends with the
    # summary, which carries the report; the other runs end with the report.
    staged = keys == [SERVER_STAGES[0], *order]
    if not staged:
        ensure(len(keys) >= 2 and keys[0] == SERVER_STAGES[0] and keys[-1] == SERVER_STAGES[1], "Stages must start with source and end with report")
        middle = keys[1:-1]
        review = review_stage_order()
        ensure(middle == [k for k in review if k in middle], "Task stages out of order or repeated")
        ensure(all(k in middle for k in review if k not in ("build", "test")), "Missing task stage")
    for s in stages:
        ensure(s["reasons"] == sorted(set(s["reasons"])), "Stage reasons must be sorted and distinct")
        ensure(s["finished"] == s["succeeded"] + sum(s["counts"].values()), "Stage finished count mismatch")
        if s["key"] in SERVER_STAGES:
            ensure(s["planned"] is None and s["finished"] == 0, "Server-derived stage carries task counts")
            continue
        planned = s["planned"]
        if s["state"] == "plan_pending":
            ensure(planned is None and s["finished"] == 0, "Pending plan with a denominator")
        if s["state"] == "no_tasks":
            ensure(planned == 0, "Empty stage with planned tasks")
        if planned is not None:
            ensure(s["finished"] <= planned, "More finished than planned")
        if s["state"] in ("waiting", "running", "plan_pending", "no_tasks"):
            ensure(s["finished_at"] is None, "Open stage has an end time")
        if s["state"] == "succeeded":
            ensure(not s["counts"] and (planned is None or s["succeeded"] == planned), "Succeeded stage with failures")
        # What a stage's record says belongs to its end, the conversation it
        # holds to its running; only a run analysed stage by stage has either.
        record, talk = s["record_status"], s["conversation"]
        ensure(record is None or (staged and s["finished_at"] is not None), "A record's status on a stage that has not ended")
        ensure(talk is None or (staged and s["state"] == "running" and talk["number"] <= talk["total"]), "A conversation of a stage that is not running")


def check_phases(view: dict, order: list[str], *, published_review: bool | None = False) -> None:
    """Recount the projection, including partial results of successful tasks."""
    if "phases" not in view:
        return
    phases = view["phases"]
    records = {s["key"]: s for s in view["stages"] if s["key"] != "source"}
    ensure(list(records) == order, "Phase projection requires complete stage references")
    ensure([p["key"] for p in phases] == list(PHASES), "Unexpected analysis phase order")
    ensure(all(tuple(p["stages"]) == PHASES[p["key"]] for p in phases), "Unexpected phase membership")
    if published_review is None:
        # Project activity has no workflow version. Accept either contract
        # for a settled run, but never mix them within a single response.
        published_review = all(p["record_status"] is not None for p in phases)
    for phase in phases:
        members = [records[k] for k in phase["stages"]]
        for name in ("planned", "finished", "succeeded"):
            values = [s[name] for s in members]
            ensure(phase[name] == (None if None in values else sum(values)), "Incorrect phase task count")
        states = {s["record_status"] for s in members} - {"not_applicable"}
        if published_review and None in states:
            states.remove(None)
            states.add("not_done")
        expected_result = (None if None in states else "not_applicable" if not states else
                           "partial" if len(states) > 1 else next(iter(states)))
        ensure(phase["record_status"] == expected_result, "Phase result disagrees with records")


def check_activity(doc: dict, order: list[str]) -> None:
    """Cross-field rules of a project activity (docs/API.md)."""
    ensure((doc["run"] is None) == (doc["detail"] is None), "Activity detail must be null exactly without a run")
    if doc["run"] is None:
        ensure(doc["stages"] == [] and doc["other_active_runs"] == 0 and doc["waiting_reason"] is None and doc["last_event_at"] is None, "Activity data without a run")
        return
    ensure(doc["waiting_reason"] is None or doc["run"]["status"] == "queued", "Waiting reason for a run that is not queued")
    check_stages(doc["detail"], doc["stages"], order)
    settled = doc["run"]["status"] in ("completed", "partial", "failed", "cancelled", "recovery_required")
    check_phases(doc, order, published_review=None if settled and doc["last_report"] else False)


def api_validator(name: str) -> Draft202012Validator:
    """A JSON Schema validator for components/schemas/<name> of api/openapi.yaml."""
    document = yaml_file(ROOT / "api/openapi.yaml")
    root = {"$schema": "https://json-schema.org/draft/2020-12/schema", "$ref": "#/components/schemas/" + name, "components": document["components"]}
    Draft202012Validator.check_schema(root)
    return Draft202012Validator(root, format_checker=FormatChecker())


def check_schedule_contracts() -> None:
    """Schedules, plan revision/weighted progress and the run event stream.

    Examples validate against OpenAPI; enums and bounds agree across OpenAPI,
    migration 0007 and the Go constants; derived progress fields are
    recomputed; the SSE example has contiguous ids, allowlisted payload fields
    and ends with the RunView example. Plus negative cases.
    """
    api = yaml_file(ROOT / "api/openapi.yaml")["components"]["schemas"]
    migration = (ROOT / "migrations/sql/0007_schedules_and_plan_progress.sql").read_text(encoding="utf-8")
    go = lambda name: (ROOT / name).read_text(encoding="utf-8")
    consts = lambda text, prefix: {v for _, v in re.findall(r"\b" + prefix + r"([A-Z]\w*)\s*=\s*\"([a-z_]+)\"", text)}
    stored = lambda column: set(re.findall(r"'([a-z_]+)'", re.search(column + r"\s+text\s+NOT NULL CHECK \(" + column + r" IN \(([^)]*)\)\)", migration).group(1)))
    cron, schedules = go("internal/schedule/cron.go"), go("internal/storage/postgres/schedules.go")
    sse, progress = go("internal/httpapi/sse.go"), go("internal/progress/progress.go")
    for column, name, prefix in (("overlap", "ScheduleOverlap", "Overlap"), ("misfire", "ScheduleMisfire", "Misfire")):
        ensure(set(api[name]["enum"]) == stored(column) == consts(cron, prefix), "Schedule " + column + " enum mismatch: OpenAPI/migration 0007/internal/schedule")
    states = set(api["ScheduleOccurrence"]["properties"]["state"]["enum"]) | {"pending"}
    ensure(states == stored("state") == consts(schedules, "Occurrence"), "Occurrence state enum mismatch: OpenAPI/migration 0007/store")
    reasons = api["ScheduleOccurrence"]["properties"]["reason"]["oneOf"][1]["enum"]
    ensure(set(reasons) == consts(schedules, "Reason"), "Occurrence reason enum mismatch: OpenAPI/store")
    ensure(set(api["StreamControl"]["properties"]["reason"]["enum"]) == consts(sse, "Resync") | consts(sse, "Closed"), "Stream reason enum mismatch: OpenAPI/sse.go")
    ensure(api["RunView"]["properties"]["progress"]["properties"]["weight_basis"]["oneOf"][1]["enum"] == sorted(consts(progress, "Basis"), key=["task_count", "declared", "mixed"].index), "Weight basis enum mismatch: OpenAPI/progress")
    allowed = set(re.findall(r'"(\w+)": true', re.search(r"var eventFields = map\[string\]bool\{(.*?)\n\}", sse, re.S).group(1)))
    ensure(allowed == set(api["RunEventData"]["x-codeye-payload-fields"]), "SSE payload allowlist mismatch: OpenAPI/sse.go")
    events = yaml_file(ROOT / "api/openapi.yaml")["paths"]["/api/v1/attempts/{attempt_id}/events"]["post"]
    payloads = events["requestBody"]["content"]["application/json"]["schema"]["properties"]["payload"]["oneOf"]
    declared = [p["properties"]["weight"] for p in payloads if "weight" in p.get("properties", {})]
    bounds = re.search(r"weight IS NULL OR weight BETWEEN (\d+) AND (\d+)", migration)
    go_bounds = re.search(r"func validWeight\(w int\) bool \{ return w >= (\d+) && w <= (\d+) \}", go("internal/storage/postgres/evidence.go"))
    ensure(len(declared) == 1 and bounds is not None and go_bounds is not None, "Task weight bound definitions not found")
    low, high = int(bounds.group(1)), int(bounds.group(2))
    ensure((low, high) == (int(go_bounds.group(1)), int(go_bounds.group(2))) == (declared[0]["minimum"], declared[0]["maximum"])
           == (api["PlanChange"]["properties"]["weight"]["minimum"], api["PlanChange"]["properties"]["weight"]["maximum"]), "Task weight bounds mismatch")

    schedule_validator, run_validator = api_validator("Schedule"), api_validator("RunView")
    row_validator, control_validator = api_validator("RunEventData"), api_validator("StreamControl")
    listing = json_file(ROOT / "examples/schedules.json")
    run = json_file(ROOT / "examples/run-progress.json")
    skipped_run = json_file(ROOT / "examples/run-skipped.json")
    staged_run = json_file(ROOT / "examples/run-stages.json")
    order = stage_vocabulary()[0]
    check_stage_records(api)
    queue = json_file(ROOT / "examples/agent-queue.json")
    api_validator("AgentQueue").validate(queue)
    ensure(sum(queue["waiting"].values()) == queue["queued"], "Agent waiting reasons disagree")
    for stat in ("active", "queued", "recovery_required"):
        ensure(sum(node[stat] for node in queue["nodes"]) == queue[stat], "Agent node counts disagree")
    work = {"id": staged_run["id"], "task_id": staged_run["project_id"], "operation": "acquire",
            "key": "documents.source.1", "role": "documents", "predecessors": [], "resource": "read",
            "input_sha256": "1" * 64, "scope_sha256": "2" * 64, "connection_sha256": "3" * 64}
    validate = api_validator("AgentWork")
    validate.validate(work)
    validate.validate(dict(work, operation="finish", outcome="succeeded", result_sha256="4" * 64))
    expect_invalid("unconfirmed agent result", validate.validate, dict(work, operation="finish", outcome="succeeded"))
    expect_invalid("model endpoint in agent queue", validate.validate, dict(work, endpoint="invalid"))

    def check_schedules(doc: dict) -> None:
        ensure(set(doc) == {"items", "can_manage"} and isinstance(doc["can_manage"], bool), "Schedule list shape")
        for item in doc["items"]:
            schedule_validator.validate(item)
            ensure(item["enabled"] or item["next_run_at"] is None, "Disabled schedule with a next occurrence")
            ensure(item["skip_unchanged"] is None or item["skips_unchanged"] == item["skip_unchanged"], "A schedule's own skip choice is the one in effect")
            last = item["last_occurrence"]
            if last is not None:
                ensure((last["state"] == "enqueued") == (last["run_id"] is not None) == (last["reason"] is None), "Occurrence run/reason mismatch")
                ensure((last["run_id"] is None) == (last["run_status"] is None), "Occurrence run status without a run")
                ensure((last["basis_run_id"] is not None) == (last["run_status"] == "skipped"), "A basis run exactly for a skipped run")
                ensure(last["missed_from"] is None or last["missed_from"] < last["scheduled_for"], "missed_from must precede the occurrence")
                ensure(item["next_run_at"] is None or item["next_run_at"] > last["scheduled_for"], "Next occurrence is not after the last one")
        ensure(len({i["id"] for i in doc["items"]}) == len(doc["items"]), "Duplicate schedule")

    def check_progress(doc: dict) -> None:
        run_validator.validate(doc)
        final = doc["status"] in TERMINAL_RUN_STATUSES
        ensure(final == (doc["finished_at"] is not None), "finished_at must be set exactly for a final run")
        ensure(("skip" in doc) == (doc["status"] == "skipped"), "skip exactly for a skipped run")
        ensure(doc["status"] != "skipped" or (doc["snapshot_id"] is None and doc.get("report") is None), "A skipped run has no snapshot or report")
        ensure(doc["started_at"] is None or doc["started_at"] >= doc["created_at"], "Run started before it was requested")
        both = doc["started_at"] is not None and doc["finished_at"] is not None
        from datetime import datetime

        def instant(value: str):
            return datetime.fromisoformat(value.replace("Z", "+00:00"))

        ensure((doc["duration_seconds"] is not None) == both, "duration_seconds needs started_at and finished_at")
        if both:
            ensure(doc["duration_seconds"] == int((instant(doc["finished_at"]) - instant(doc["started_at"])).total_seconds()), "duration_seconds is not finished_at - started_at")
        p = doc["progress"]
        check_stages(p["detail"], p["stages"], order)
        published = bool((final or doc["status"] == "recovery_required") and doc.get("analysis_revision") and doc.get("report"))
        check_phases(p, order, published_review=published)
        derived = (p["estimated_percent"], p["planned_weight"], p["finished_weight"], p["weight_basis"])
        if p["plan_revision"] is None:
            ensure(derived == (None, None, None, None) and p["plan_changes"] == [], "Plan fields before the plan is fixed")
            return
        ensure(p["plan_revision"] == 1 + len(p["plan_changes"]), "Plan revision does not match plan changes")
        tasks = [s for s in p["stages"] if s["planned"] is not None]
        ensure(p["total_tasks"] == sum(s["planned"] for s in tasks) and p["completed_tasks"] == sum(s["finished"] for s in tasks), "Task counts mismatch: progress/stages")
        planned = p["planned_weight"] - sum(c["weight"] for c in p["plan_changes"])
        for revision, change in enumerate(p["plan_changes"], start=2):
            planned += change["weight"]
            ensure(change["revision"] == revision and change["planned_weight"] == planned, "Plan change sequence drift")
        ensure(planned == p["planned_weight"] and 0 <= p["finished_weight"] <= planned, "Planned weight drift")
        ensure(p["weight_basis"] != "task_count" or planned == p["total_tasks"], "task_count basis with declared weights")
        expected = None if planned == 0 else int(p["finished_weight"] * 1000 / planned + 0.5) / 10
        ensure(p["estimated_percent"] == expected, "Estimated percent is not finished/planned weight")

    def check_stream(text: str) -> None:
        messages = []
        for block in text.split("\n\n"):
            fields = dict(line.split(": ", 1) for line in block.strip("\n").split("\n") if line)
            if "data" in fields:
                messages.append((fields.get("id"), fields.get("event"), json.loads(fields["data"])))
        ensure(text.startswith("retry: ") and messages, "Stream example shape")
        cursor, version, view = None, 0, None
        for seq, event, data in messages:
            ensure(data.get("id" if event == "run.view" else "run_id") == run["id"], "Stream message for another run")
            if event is None:
                row_validator.validate(data)
                ensure(seq is not None and int(seq) == data["sequence"] and (cursor is None or data["sequence"] == cursor + 1), "Event ids not contiguous")
                ensure(set(data) - {"run_id", "sequence", "version", "type", "at"} <= allowed, "Event row carries a field outside the allowlist")
                ensure(data["version"] >= version, "Run version decreased")
                cursor, version = data["sequence"], data["version"]
                continue
            ensure(seq is None, "Control message moves the cursor")
            if event == "run.view":
                check_progress(data)
                ensure(cursor is not None and data["event_sequence"] >= cursor and data["version"] >= version, "Run view older than the delivered events")
                view = data
            else:
                ensure(event in ("heartbeat", "state.resync", "closed"), "Unknown stream event: " + event)
                control_validator.validate(data)
                ensure((event == "heartbeat") == ("reason" not in data), "Heartbeat/reason mismatch")
        ensure(view == run, "Stream run.view differs from examples/run-progress.json")

    stream = (ROOT / "examples/run-events.txt").read_text(encoding="utf-8")
    check_schedules(listing)
    check_progress(run)
    check_stream(stream)
    # A run analysed stage by stage: what the records of the ended stages say
    # and the conversation the running one holds.
    check_progress(staged_run)
    shown = {s["key"]: s for s in staged_run["progress"]["stages"]}
    ensure({s["record_status"] for s in shown.values()} >= {"done", "partial", "not_done"} and shown["code_review"]["conversation"] is not None,
           "The staged run example needs ended records and a conversation")
    trigger = run["trigger"]
    linked = [i for i in listing["items"] if i["id"] == trigger.get("schedule_id")]
    ensure(trigger["kind"] == "schedule" and len(linked) == 1 and linked[0]["last_occurrence"]["run_id"] == run["id"]
           and linked[0]["last_occurrence"]["scheduled_for"] == trigger["scheduled_for"], "Scheduled run is not the schedule's last occurrence")
    ensure(linked[0]["last_occurrence"]["run_status"] == run["status"], "The occurrence's run status is not the run's")
    # A scheduled run skipped because its inputs did not change (A97): the
    # schedule's last occurrence names it and the run whose report stands.
    check_progress(skipped_run)
    skip_trigger = skipped_run["trigger"]
    owner = [i for i in listing["items"] if i["id"] == skip_trigger.get("schedule_id")]
    ensure(skipped_run["status"] == "skipped" and len(owner) == 1 and owner[0]["last_occurrence"]["run_id"] == skipped_run["id"]
           and owner[0]["last_occurrence"]["run_status"] == "skipped" and owner[0]["last_occurrence"]["basis_run_id"] == skipped_run["skip"]["basis_run_id"],
           "Skipped run is not its schedule's last occurrence with the same basis")
    ensure(skipped_run["skip"]["reason"] == "inputs_unchanged" and skipped_run["progress"]["total_tasks"] is None
           and all(s["state"] == ("succeeded" if s["key"] == "source" else "skipped") for s in skipped_run["progress"]["stages"]), "Skipped run stages")

    negatives = 0

    def reject(name: str, function, data) -> None:
        nonlocal negatives
        expect_invalid(name, function, data)
        negatives += 1

    bad = copy.deepcopy(run)
    bad["progress"]["plan_revision"] = 3
    reject("plan revision drift", check_progress, bad)
    bad = copy.deepcopy(run)
    bad["skip"] = skipped_run["skip"]
    reject("skip on a run that is not skipped", check_progress, bad)
    bad = copy.deepcopy(skipped_run)
    bad["snapshot_id"] = run["snapshot_id"]
    reject("skipped run with a snapshot", check_progress, bad)
    bad = copy.deepcopy(run)
    bad["finished_at"] = "2026-11-18T03:05:00Z"
    reject("finish time on a running run", check_progress, bad)
    bad = copy.deepcopy(run)
    bad["status"], bad["finished_at"], bad["duration_seconds"] = "failed", "2026-11-18T03:05:01Z", 7
    reject("duration that is not the difference", check_progress, bad)
    bad = copy.deepcopy(run)
    bad["progress"]["estimated_percent"] = 30.0
    reject("percent not from weights", check_progress, bad)
    bad = copy.deepcopy(run)
    bad["progress"]["plan_changes"][0]["reason"] = "heartbeat"
    reject("plan change from a heartbeat", check_progress, bad)
    bad = copy.deepcopy(staged_run)
    bad["progress"]["phases"][4]["record_status"] = "not_done"
    reject("missing record counted before publication", check_progress, bad)
    projection = copy.deepcopy(staged_run["progress"])
    for phase, status in zip(projection["phases"][3:], ("partial", "not_done", "not_done"), strict=True):
        phase["record_status"] = status
    check_phases(projection, order, published_review=True)
    projection["phases"][4]["record_status"] = None
    reject("partial mix of projected and pending results", lambda p: check_phases(p, order, published_review=None), projection)
    bad = copy.deepcopy(staged_run)
    bad["progress"]["phases"][4]["stages"][1] = "build"
    reject("counting a stage twice across phases", check_progress, bad)
    bad = copy.deepcopy(staged_run)
    bad["progress"]["phases"][1]["record_status"] = "done"
    reject("succeeded tasks hide a partial record", check_progress, bad)
    bad = copy.deepcopy(staged_run)
    bad["progress"]["phases"][2]["planned"] += 1
    reject("phase totals differ from technical records", check_progress, bad)
    bad = copy.deepcopy(staged_run)
    bad["progress"]["stages"][8]["record_status"] = "done"
    reject("record status of a running stage", check_progress, bad)
    bad = copy.deepcopy(staged_run)
    bad["progress"]["stages"][7]["record_status"] = "succeeded"
    reject("task state as a record status", check_progress, bad)
    bad = copy.deepcopy(staged_run)
    bad["progress"]["stages"][8]["conversation"]["number"] = 9
    reject("conversation past the last", check_progress, bad)
    bad = copy.deepcopy(run)
    bad["progress"]["stages"][1]["record_status"] = "done"
    reject("record status outside a staged run", check_progress, bad)
    bad = copy.deepcopy(listing)
    bad["items"][0]["misfire"] = "catch_up"
    reject("unbounded catch-up policy", check_schedules, bad)
    bad = copy.deepcopy(listing)
    bad["items"][1]["next_run_at"] = "2026-11-19T07:30:00Z"
    reject("disabled schedule with next occurrence", check_schedules, bad)
    reject("gap in event ids", check_stream, stream.replace("id: 22\n", "id: 23\n").replace('"sequence":22,', '"sequence":23,'))
    reject("node identity in event row", check_stream, stream.replace('"status":"failed",', '"status":"failed","node_id":"n1",'))
    reject("control message with id", check_stream, stream.replace("event: heartbeat\n", "id: 23\nevent: heartbeat\n"))
    print(f"PASS: schedule/progress/stream contracts (4 examples; overlap/misfire/occurrence/reason/stream/weight enums and bounds; {negatives} negative cases)")


def check_comparison_contracts(published: dict) -> None:
    """Run comparison and human finding reviews (docs/REPORT.md).

    Examples validate against OpenAPI; disposition/state/reason/match enums
    agree across OpenAPI, migration 0008, the report schema and the Go
    constants; counts are recomputed from entries, summaries from findings;
    a resolved entry never comes from a model and an absent one always has a
    reason. Plus negative cases.
    """
    api = yaml_file(ROOT / "api/openapi.yaml")["components"]["schemas"]
    migration = (ROOT / "migrations/sql/0008_finding_reviews.sql").read_text(encoding="utf-8")
    go = lambda name: (ROOT / name).read_text(encoding="utf-8")
    consts = lambda text, prefix: {v for _, v in re.findall(r"\b" + prefix + r"(\w*)\s*=\s*\"([a-z_]+)\"", text)}
    compare, reviews = go("internal/history/compare.go"), go("internal/history/reviews.go")
    stored = set(re.findall(r"'([a-z_]+)'", re.search(r"disposition\s+text\s+NOT NULL CHECK \(disposition IN \(([^)]*)\)\)", migration).group(1)))
    finding_schema = json_file(ROOT / "schemas/finding.schema.json")
    validate_go = go("internal/report/validate.go")
    go_dispositions = set(re.findall(r'"([a-z_]+)": true', re.search(r"dispositions\s*=\s*map\[string\]bool\{([^}]*)\}", validate_go).group(1)))
    ensure(set(api["Disposition"]["enum"]) == stored == set(finding_schema["properties"]["disposition"]["enum"]) == go_dispositions,
           "Disposition enum mismatch: OpenAPI/migration 0008/finding schema/report")
    ensure(api["ComparisonState"]["enum"] == [v for v in re.findall(r"State\w+\s*=\s*\"([a-z_]+)\"", compare)], "Comparison state enum mismatch: OpenAPI/history")
    reasons = api["ComparisonEntry"]["properties"]["reason"]["oneOf"][1]["enum"]
    ensure(set(reasons) == consts(compare, "Reason"), "Comparison reason enum mismatch: OpenAPI/history")
    ensure(set(api["RunComparison"]["properties"]["not_comparable_reason"]["oneOf"][1]["enum"]) == consts(compare, "NotComparable"), "Not-comparable reason mismatch: OpenAPI/history")
    ensure(set(api["RunComparison"]["properties"]["compared"]["enum"]) == consts(compare, "Compared"), "Compared scope mismatch: OpenAPI/history")
    statuses = json_file(ROOT / "schemas/report.schema.json")["$defs"]["analysisStage"]["properties"]["status"]["enum"]
    for side in ("baseline", "current"):
        ensure(api["RunComparison"]["properties"]["stages"]["items"]["properties"][side]["enum"] == [*statuses, None], "Stage status mismatch: OpenAPI/report schema")
    matches = api["RunComparison"]["properties"]["findings"]["items"]["properties"]["review_match"]["enum"]
    ensure(set(matches) == consts(reviews, "Match"), "Review match enum mismatch: OpenAPI/history")
    ensure(set(api["RunComparison"]["properties"]["counts"]["required"]) == set(api["ComparisonState"]["enum"]), "Counts keys are not the comparison states")

    comparison_validator, review_validator = api_validator("RunComparison"), api_validator("FindingReview")
    comparison = json_file(ROOT / "examples/comparison.json")
    listing = json_file(ROOT / "examples/finding-reviews.json")
    hidden = {"accepted_risk", "false_positive", "suppressed"}

    def check_comparison(doc: dict) -> None:
        comparison_validator.validate(doc)
        ensure((doc["baseline"] is None) == (doc["not_comparable_reason"] == "no_baseline"), "Baseline/no_baseline mismatch")
        ensure(doc["comparable"] == (doc["not_comparable_reason"] is None), "comparable/not_comparable_reason mismatch")
        # Differences stay visible when the schemes differ (builder_version tells why); entries do not.
        ensure(doc["comparable"] or doc["entries"] == [], "Entries in a comparison that is not comparable")
        ensure(doc["baseline"] is not None or doc["differences"] == [], "Differences without a baseline")
        ensure(doc["compared"] == "all_results" or not doc["stages"], "Stages side by side while only tool results are compared")
        ensure(doc["compared"] == "all_results" or all(e["producer"] == "tool" for e in doc["entries"]), "A model finding in a comparison of tool results")
        states = [e["state"] for e in doc["entries"]]
        ensure(doc["counts"] == {s: states.count(s) for s in api["ComparisonState"]["enum"]}, "Counts are not recomputed from entries")
        # A problem that went on from the last analysis has an entry of its own beside those of its fingerprint.
        listed = [(e["fingerprint"], side, i) for e in doc["entries"] for side in ("current", "baseline") for i in {o["finding_id"] for o in e[side]}]
        ensure(len(set(listed)) == len(listed), "A finding in two comparison entries of its fingerprint")
        by_fp = {e["fingerprint"] for e in doc["entries"]}
        found_fixed = {(f["fingerprint"], f["finding_id"]) for f in doc["findings"] if f["state"] == "resolved_observed"}
        # Rule-context equality is checked at the affected path in history.
        # Analyzer-level differences do not expose that coverage.
        for e in doc["entries"]:
            # Besides a tool, two things observe that a problem is gone: the check of a saved checklist item that was made again and passed (A224),
            # and the recheck that found the problem fixed, which is then a finding of the current report too.
            seen = e["producer"] == "tool" or (e["analyzer"] == "stages" and (
                e["rule"] in ("check:test.fail", "check:app.fail", "check:load.broken") and e["paths"] == [] or
                [(e["fingerprint"], o["finding_id"]) for o in e["baseline"] if (e["fingerprint"], o["finding_id"]) in found_fixed] != []))
            ensure(e["state"] != "resolved_observed" or (seen and e["current"] == [] and e["baseline"] and e["reason"] is None), "Resolved entry not observed by a tool, a check made again or the recheck")
            ensure(e["state"] != "absent_unverified" or (e["current"] == [] and e["baseline"] and e["reason"] is not None), "Absent entry without a reason")
            ensure(e["reason"] != "active_observation_remains" or (e["state"] == "absent_unverified" and e["producer"] == "tool"), "Active observation outside a vanished tool finding")
            ensure(e["state"] != "new" or (e["baseline"] == [] and e["current"]), "New entry with a baseline occurrence")
            ensure(e["state"] not in ("persisting", "changed") or (e["current"] and e["baseline"] and e["reason"] is None), "Matched entry missing a side")
            ensure((e["state"] == "changed") == bool(set(e["changes"]) - {"lines"}) or e["state"] not in ("persisting", "changed"), "changed/persisting disagree with changes")
            ensure(not e["ambiguous"] or max(len(e["current"]), len(e["baseline"])) > 1, "Ambiguous entry with single occurrences")
            ensure(all(m in by_fp and m != e["fingerprint"] for m in e["move_candidates"]), "Move candidate is not another entry")
        ids = [f["finding_id"] for f in doc["findings"]]
        ensure(len(set(ids)) == len(ids), "Duplicate finding in overlay")
        current = {o["finding_id"]: e for e in doc["entries"] for o in e["current"]}
        for f in doc["findings"]:
            e = current.get(f["finding_id"])
            ensure(e is None or (f["fingerprint"] == e["fingerprint"] and f["state"] == e["state"]), "Overlay state differs from its entry")
            ensure(doc["comparable"] or f["state"] is None, "State on a finding of a comparison that is not comparable")
            r, m = f["review"], f["review_match"]
            ensure((r is None) == (m == "none"), "Review/match mismatch")
            if m == "applied":
                ensure(f["current_disposition"] == r["disposition"] and r["disposition"] != "open" and not r["expired"], "Applied review not in effect")
            elif m != "none":
                ensure(f["current_disposition"] == "open", "Unapplied review changed the current disposition")
            ensure(m != "expired" or r["expired"], "Expired match on an unexpired review")
            # A finding's issue is kept on its fp2 identity; a finding without one has none.
            ensure("issue" not in f or f["fingerprint"] is not None, "Issue on a finding without an identity")
        for key in ("at_publication", "current"):
            field = "publication_disposition" if key == "at_publication" else "current_disposition"
            n = sum(f[field] in hidden for f in doc["findings"])
            ensure(doc["summary"][key]["hidden_findings"] == n and doc["summary"][key]["total_findings"] == len(doc["findings"]), "Summary " + key + " not from findings")

    def check_reviews(doc: dict) -> None:
        ensure(set(doc) == {"items", "next_cursor", "can_review"}, "Finding review list shape")
        versions = {}
        for item in doc["items"]:
            review_validator.validate(item)
            ensure(item["reason"].strip() != "", "Blank review reason")
            ensure(item["disposition"] != "open" or (item["expires_at"] is None and item["path_prefix"] is None), "Open review with expiry or path scope")
            ensure(item["expires_at"] is None or item["expires_at"] > item["created_at"], "Review expiry before it was recorded")
            versions.setdefault(item["fingerprint"], []).append(item["version"])
        ensure(all(sorted(v, reverse=True) == v and len(set(v)) == len(v) for v in versions.values()), "Review versions not newest first")

    check_comparison(comparison)
    check_reviews(listing)
    applied = [f for f in comparison["findings"] if f["review_match"] == "applied"]
    ensure(applied and all(f["review"]["version"] == max(i["version"] for i in listing["items"] if i["fingerprint"] == f["fingerprint"]) for f in applied),
           "Applied review is not the latest version of examples/finding-reviews.json")
    ensure(all("fingerprint" not in f and "fingerprint_basis" not in f for f in published["findings"]), "Code-free export carries finding identity")

    negatives = 0

    def reject(name: str, function, data) -> None:
        nonlocal negatives
        expect_invalid(name, function, data)
        negatives += 1

    resolved = next(i for i, e in enumerate(comparison["entries"]) if e["state"] == "resolved_observed")
    bad = copy.deepcopy(comparison)
    bad["entries"][resolved]["producer"] = "model"
    reject("model candidate resolved", check_comparison, bad)
    bad["entries"][resolved].update(analyzer="stages", rule="check:app.fail", paths=[])
    check_comparison(bad)
    bad["entries"][resolved]["rule"] = "candidate:correctness"
    reject("problem with a place resolved without a tool", check_comparison, bad)
    # The recheck found it fixed: the current report lists it, and its entry stands beside that of another problem of its fingerprint.
    gone = bad["entries"][resolved]["baseline"][0]
    bad["findings"].append({**next(f for f in bad["findings"] if f["review_match"] == "none"), "finding_id": gone["finding_id"], "fingerprint": bad["entries"][resolved]["fingerprint"], "state": "resolved_observed"})
    for key in ("at_publication", "current"):
        bad["summary"][key]["total_findings"] += 1
    bad["entries"].append({**bad["entries"][resolved], "state": "new", "baseline": [], "current": [{**gone, "finding_id": "problem_another-name"}]})
    bad["counts"]["new"] += 1
    check_comparison(bad)
    bad["entries"][-1]["baseline"] = [gone]
    reject("one finding in two entries", check_comparison, bad)
    bad = copy.deepcopy(comparison)
    bad["entries"][resolved]["state"] = "absent_unverified"
    reject("absent without reason", check_comparison, bad)
    staged = copy.deepcopy(comparison)
    staged["stages"] = [{"id": "test", "title": "테스트", "baseline": "partial", "current": "done"}, {"id": "app", "title": "앱 실행·QA", "baseline": None, "current": "not_applicable"}]
    check_comparison(staged)
    staged["compared"] = "tool_results"
    reject("stages beside a comparison of tool results", check_comparison, staged)
    bad = copy.deepcopy(comparison)
    bad["compared"] = "tool_results"
    bad["entries"][resolved]["producer"], bad["entries"][resolved]["state"], bad["entries"][resolved]["reason"] = "model", "absent_unverified", "model_absence_not_observation"
    bad["counts"]["resolved_observed"] -= 1
    bad["counts"]["absent_unverified"] += 1
    reject("model finding among compared tool results", check_comparison, bad)
    bad = copy.deepcopy(comparison)
    bad["counts"]["persisting"] += 1
    reject("counts not from entries", check_comparison, bad)
    bad = copy.deepcopy(comparison)
    bad["summary"]["current"]["hidden_findings"] = 0
    reject("hidden count not from findings", check_comparison, bad)
    bad = copy.deepcopy(comparison)
    i = next(i for i, f in enumerate(bad["findings"]) if f["review_match"] == "applied")
    bad["findings"][i]["review_match"] = "candidate"
    reject("candidate match hides a finding", check_comparison, bad)
    bad = copy.deepcopy(comparison)
    bad["findings"][0]["publication_disposition"] = "ignored"
    reject("unknown disposition", check_comparison, bad)
    bad = copy.deepcopy(comparison)
    i = next(i for i, f in enumerate(bad["findings"]) if "issue" in f)
    bad["findings"][i]["issue"]["url"] = "javascript:alert(1)"
    reject("issue address that is not https", check_comparison, bad)
    analyzer = comparison["entries"][resolved]["analyzer"]
    unrelated = copy.deepcopy(comparison)
    unrelated["differences"].append({"key": "tool:" + analyzer + ":version", "baseline": "go1.27.4", "current": "go1.27.4,go1.28.0"})
    check_comparison(unrelated)
    observed = copy.deepcopy(comparison)
    observed["entries"][resolved].update(state="absent_unverified", reason="active_observation_remains")
    observed["counts"].update(absent_unverified=1, resolved_observed=0)
    check_comparison(observed)
    observed["entries"][resolved]["producer"] = "model"
    reject("active tool observation on a model candidate", check_comparison, observed)
    bad = copy.deepcopy(listing)
    bad["items"][0]["reason"] = "   "
    reject("blank review reason", check_reviews, bad)
    bad = copy.deepcopy(listing)
    bad["items"][0]["fingerprint"] = "go-vet-fp-v1:1234"
    reject("review of a non-fp2 fingerprint", check_reviews, bad)
    print(f"PASS: comparison/review contracts (2 examples; disposition/state/reason/match enums across OpenAPI, migration 0008, schema and Go; {negatives} negative cases)")


def account_vocabulary() -> dict:
    """The audit action, actor kind and target type vocabularies as written in
    the migrations (the newest migration from 0010 on that sets each CHECK),
    the Go store (internal/storage/postgres/audit.go) and OpenAPI
    (docs/SECURITY.md#감사), plus the Go detail-key allowlist."""
    migrations = sorted(p for p in (ROOT / "migrations/sql").glob("*.sql") if p.name[:4] >= "0010")
    ensure(bool(migrations) and migrations[0].name.startswith("0010_"), "Missing migration 0010")
    sources = [p.read_text(encoding="utf-8") for p in reversed(migrations)]

    def check_list(column: str) -> list[str]:
        for sql in sources:
            match = re.search(r"\b" + column + r" IN \((.*?)\)\)", sql, re.S)
            if match is not None:
                return re.findall(r"'([a-z_.]+)'", match.group(1))
        ensure(False, "No migration has a " + column + " CHECK")
        return []

    go = (ROOT / "internal/storage/postgres/audit.go").read_text(encoding="utf-8")
    consts = dict(re.findall(r'^\s*(Audit\w+)\s*=\s*"([a-z_.]+)"', go, re.M))
    actors = re.findall(r'^\s*Actor\w+\s*=\s*"([a-z_]+)"', go, re.M)
    listed = re.search(r"var auditActions = map\[string\]bool\{(.*?)\n\}", go, re.S)
    keys = re.search(r"var auditDetailKeys = map\[string\]bool\{(.*?)\n\}", go, re.S)
    ensure(bool(consts) and bool(actors) and listed is not None and keys is not None, "Go audit vocabulary not found")
    allowed = [consts.get(name, "?" + name) for name in re.findall(r"(Audit\w+):\s*true", listed.group(1))]
    api = yaml_file(ROOT / "api/openapi.yaml")["components"]["schemas"]
    event = api["AuditEvent"]["properties"]
    return {
        "actions": {"migrations": check_list("action"), "Go constants": list(consts.values()), "Go auditActions": allowed,
                    "OpenAPI AuditAction": api["AuditAction"]["enum"]},
        "actors": {"migrations": check_list("actor_kind"), "Go constants": actors, "OpenAPI AuditEvent": event["actor_kind"]["enum"]},
        "targets": {"migrations": check_list("target_type"), "OpenAPI AuditEvent": [t for t in event["target_type"]["enum"] if t is not None]},
        "detail_keys": set(re.findall(r'"([a-z_]+)":\s*true', keys.group(1))),
    }


def check_account_vocabulary(vocabulary: dict) -> None:
    for name in ("actions", "actors", "targets"):
        lists = vocabulary[name]
        reference = next(iter(lists.values()))
        for source, values in lists.items():
            ensure(len(values) == len(set(values)), f"Duplicate audit {name} in {source}")
            ensure(set(values) == set(reference), f"Audit {name} differ: {source} vs migrations: {sorted(set(values) ^ set(reference))}")
    secret = re.compile(r"password|token|secret|hash|salt|prompt|reasoning|path$|^path")
    leaked = [key for key in vocabulary["detail_keys"] if secret.search(key) and key != "must_change_password"]
    ensure(not leaked, "Audit detail allowlist names a secret or path: " + ", ".join(sorted(leaked)))


def check_account_contracts() -> None:
    """Accounts, members and the audit log (docs/API.md#계정과-관리자): the
    example documents fit their OpenAPI schemas, the closed audit vocabulary
    is the same in the migrations, Go and OpenAPI, and every example audit
    detail uses only allowlisted keys."""
    vocabulary = account_vocabulary()
    check_account_vocabulary(vocabulary)
    example = json_file(ROOT / "examples/accounts.json")
    session, with_link, member, page = (api_validator(n) for n in ("SessionView", "UserWithLink", "Member", "AuditPage"))
    registration = api_validator("Registration")
    role = api_validator("ProjectRole")
    credential = api_validator("GitHubCredential")
    permission = api_validator("GitHubPermissionCheck")
    project_permission = api_validator("ProjectGitHubPermissions")
    personal = api_validator("GitCredential")

    def check(doc: dict) -> None:
        session.validate(doc["session"])
        registration.validate(doc["registration"])
        signed_up = doc["registration_session"]
        session.validate(signed_up)
        ensure(signed_up["email"] == doc["registration"]["email"].strip().lower(), "Registration response email is canonical")
        ensure(signed_up["has_password"] and not signed_up["is_admin"] and not signed_up["must_change_password"]
               and signed_up["username"] is None and "password" not in signed_up, "A registered user has a regular password session")
        with_link.validate(doc["created_user"])
        ensure(doc["created_user"]["user"]["must_change_password"] and not doc["created_user"]["user"]["has_password"],
               "An account created by an administrator has no password and must set one")
        ensure("#launch=" in doc["created_user"]["login_link"]["url"], "Login link carries the token in the fragment")
        project = doc["project_role"]
        role.validate(project["role"])
        ensure(project["can_run"] == (project["role"] in ("owner", "manager", "runner")) and project["can_manage"] == (project["role"] in ("owner", "manager")),
               "can_run/can_manage do not follow the role")
        for item in doc["members"]["items"]:
            member.validate(item)
        ensure([m["role"] for m in doc["members"]["items"]][:1] == ["owner"], "Member list starts with the owner")
        page.validate(doc["audit"])
        ids = [int(item["id"]) for item in doc["audit"]["items"]]
        ensure(ids == sorted(ids, reverse=True), "Audit page is newest first")
        ensure(doc["audit"]["next_cursor"] in (None, str(ids[-1])), "Audit cursor is the last id of the page")
        for item in doc["audit"]["items"]:
            ensure(set(item["detail"]) <= vocabulary["detail_keys"], "Audit detail key outside the allowlist: " + item["action"])
            ensure((item["actor_kind"] == "user") <= (item["actor_user_id"] is not None), "User actor without a user")
            ensure((item["target_type"] is None) == (item["target_id"] is None), "Audit target pair")
        creds = doc["github_credentials"]
        ensure(creds["managed"] is True and creds["check_interval_seconds"] >= 1, "GitHub credential list header")
        for item in creds["items"]:
            credential.validate(item)
            ensure(item["can_check"] == (item["state"] in ("configured", "stored_unchecked")), "Only a stored token can be checked again")
            ensure((item["state"] == "configured") == (item["reason"] is None), "A GitHub credential state other than configured has a reason")
            ensure(item["can_remove"] == (item["source"] == "administrator"), "Only a token an administrator saved can be removed")
            ensure((item["config_source"] is not None) <= (item["source"] == "administrator"), "A config source that replaces the token is named only for an administrator-saved token")
        ensure(isinstance(doc["git_credentials"].get("personal_fetch_available"), bool), "The personal token list says whether the service's agent can use one")
        for item in doc["git_credentials"]["items"]:
            personal.validate(item)
            ensure(item["personal_fetch_available"] == doc["git_credentials"]["personal_fetch_available"], "Every personal token entry carries the list's personal_fetch_available")
            stored = item["state"] != "none"
            ensure(all((item[k] is not None) == stored for k in ("login", "saved_at", "last_check")),
                   "A personal token entry has login, saved_at and last_check exactly when a token is stored")
            ensure(stored or item["token_kind"] is None, "No token kind without a stored token")
        capability_names = yaml_file(ROOT / "api/openapi.yaml")["components"]["schemas"]["GitHubCapabilityName"]["enum"]
        for perm in doc["github_permissions"]:
            permission.validate(perm)
            ensure([c["name"] for c in perm["capabilities"]] == capability_names, "Permission check lists every capability once, in order")
            ensure((perm["token_kind"] == "classic") == bool(perm["scopes"]), "A classic token is one GitHub lists scopes for; only it has scopes")
            ensure((perm["token_kind"] == "app_installation") == (perm["installation"] is not None), "Only an installation token has an installation")
            for c in perm["capabilities"]:
                # granted needs evidence: a read GitHub answered, or a classic token's scope for a write.
                ensure(c["state"] != "granted" or (c["reason"] == "read_request_succeeded" and c["name"].startswith("read_"))
                       or (c["reason"] == "classic_scope" and perm["token_kind"] == "classic" and c["name"].startswith("write_")),
                       "A capability is granted without GitHub's evidence")
                ensure(c["reason"] != "token_permissions_not_exposed" or c["state"] == "unknown", "Permissions GitHub does not expose are unknown")
                ensure(perm["repository"] is not None or c["state"] != "granted", "Nothing is granted without a repository")
        for perm in doc["project_github_permissions"]:
            project_permission.validate(perm)
            ensure((perm["host"] is None) == (perm["repository"] is None), "A project's host and repository are given together")
            if perm["unavailable_reason"] is not None:
                ensure(not perm["capabilities"] and perm["checked_at"] is None, "A project without a GitHub repository has nothing checked")
                continue
            ensure(perm["repository"] is not None and [c["name"] for c in perm["capabilities"]] == capability_names,
                   "A project's check lists every capability once, in order")
            for c in perm["capabilities"]:
                write = c["name"].startswith("write_")
                ensure(c["state"] != "granted" or (perm["checked_at"] is not None and c["reason"] == ("classic_scope" if write else "read_request_succeeded")),
                       "A project's capability is granted without GitHub's evidence")
                ensure(c["reason"] != "token_permissions_not_exposed" or c["state"] == "unknown", "Permissions GitHub does not expose are unknown for a project too")
                ensure(not write or c["credential"] != "personal", "Comments and issues are never written with a personal token")
                ensure(not write or c["credential"] != "none" or c["state"] == "missing", "Nothing is written without a token")
                ensure(not c["reason"].startswith("git_personal_token_") or c["credential"] == "personal", "A personal token's reason belongs to a personal token")

    check(example)
    negatives = 0

    def reject(name: str, function, data) -> None:
        nonlocal negatives
        expect_invalid(name, function, data)
        negatives += 1

    for name, edit in (
        ("unknown audit action", lambda d: d["audit"]["items"][0].update(action="report.viewed")),
        ("audit detail with a password", lambda d: d["audit"]["items"][2]["detail"].update(password="hunter2hunter2")),
        ("session without must_change_password", lambda d: d["session"].pop("must_change_password")),
        ("signup request sets admin role", lambda d: d["registration"].update(is_admin=True)),
        ("signup response exposes password", lambda d: d["registration_session"].update(password=d["registration"]["password"])),
        ("signup response exposes an unnormalized email", lambda d: d["registration_session"].update(email="Dana+review@EXAMPLE.Test")),
        ("reset notice without its time", lambda d: d["session"]["password_reset"].pop("reset_at")),
        ("reset notice that can be dismissed", lambda d: d["session"]["password_reset"].update(acknowledged=True)),
        ("user view with a password hash", lambda d: d["created_user"]["user"].update(password_hash="00")),
        ("member role outside the vocabulary", lambda d: d["members"]["items"][1].update(role="admin")),
        ("viewer that can run", lambda d: d["project_role"].update(role="viewer")),
        ("audit page oldest first", lambda d: d["audit"]["items"].reverse()),
        ("user actor without a user", lambda d: d["audit"]["items"][0].update(actor_user_id=None)),
        ("GitHub credential with its token", lambda d: d["github_credentials"]["items"][0].update(token="ghp_example")),
        ("GitHub credential state outside the vocabulary", lambda d: d["github_credentials"]["items"][0].update(state="valid")),
        ("re-check offered without a stored token", lambda d: d["github_credentials"]["items"][1].update(can_check=True)),
        ("remove offered for a token from the configuration", lambda d: d["github_credentials"]["items"][0].update(can_remove=True)),
        ("config source named for a token from the configuration", lambda d: d["github_credentials"]["items"][0].update(config_source="env CODEYE_PLATFORM_GITHUB_TOKEN")),
        ("personal token entry with its token", lambda d: d["git_credentials"]["items"][1].update(token="tok")),
        ("personal token state outside the vocabulary", lambda d: d["git_credentials"]["items"][1].update(state="configured")),
        ("personal token login without a stored token", lambda d: d["git_credentials"]["items"][0].update(login="dana-gh")),
        ("personal token entry without the agent flag", lambda d: d["git_credentials"]["items"][1].pop("personal_fetch_available")),
        ("personal token entry disagreeing with the list's agent flag", lambda d: d["git_credentials"]["items"][2].update(personal_fetch_available=False)),
        ("administrator count of personal tokens missing", lambda d: d["github_credentials"]["items"][0].pop("personal_tokens")),
        ("permission check with its token", lambda d: d["github_permissions"][0].update(token="ghp_example")),
        ("permission state outside the vocabulary", lambda d: d["github_permissions"][0]["capabilities"][0].update(state="valid")),
        ("unexposed permission shown as granted", lambda d: d["github_permissions"][1]["capabilities"][4].update(state="granted")),
        ("fine-grained write granted by a scope", lambda d: d["github_permissions"][1]["capabilities"][4].update(state="granted", reason="classic_scope")),
        ("permission check missing a capability", lambda d: d["github_permissions"][0]["capabilities"].pop()),
        ("scopes of a token that is not classic", lambda d: d["github_permissions"][1].update(scopes=["repo"])),
        ("project check with the token's scopes", lambda d: d["project_github_permissions"][0].update(scopes=["repo"])),
        ("project check naming an account", lambda d: d["project_github_permissions"][0].update(account="dana-gh")),
        ("project capability without its credential", lambda d: d["project_github_permissions"][0]["capabilities"][0].pop("credential")),
        ("project credential outside the vocabulary", lambda d: d["project_github_permissions"][0]["capabilities"][0].update(credential="administrator")),
        ("project comment written with a personal token", lambda d: d["project_github_permissions"][0]["capabilities"][3].update(credential="personal")),
        ("project write without a token not missing", lambda d: d["project_github_permissions"][2]["capabilities"][4].update(state="unknown")),
        ("project unexposed permission shown as granted", lambda d: d["project_github_permissions"][0]["capabilities"][3].update(state="granted")),
        ("project capability granted without asking GitHub", lambda d: d["project_github_permissions"][1].update(checked_at=None)),
        ("project check missing a capability", lambda d: d["project_github_permissions"][1]["capabilities"].pop()),
        ("project without a GitHub repository with capabilities",
         lambda d: d["project_github_permissions"][3].update(capabilities=d["project_github_permissions"][0]["capabilities"])),
        ("project personal token reason on the platform token", lambda d: d["project_github_permissions"][2]["capabilities"][0].update(credential="platform")),
        ("classic token with an empty scope list", lambda d: d["github_permissions"][3].update(scopes=[])),
    ):
        bad = copy.deepcopy(example)
        edit(bad)
        reject(name, check, bad)
    for name, edit in (
        ("audit action drift", lambda v: v["actions"]["OpenAPI AuditAction"].append("report.viewed")),
        ("audit actor drift", lambda v: v["actors"]["Go constants"].remove("system")),
        ("secret detail key", lambda v: v["detail_keys"].add("new_password")),
    ):
        bad = copy.deepcopy(vocabulary)
        edit(bad)
        reject(name, check_account_vocabulary, bad)
    print(f"PASS: account contracts ({len(vocabulary['actions']['migrations'])} audit actions across migrations, Go and OpenAPI; "
          f"examples/accounts.json; {negatives} negative cases)")


TERMINAL_RUN_STATUSES = ("completed", "partial", "failed", "cancelled", "skipped")


def check_checklist_contracts() -> None:
    """A project's checklist (docs/API.md#점검-목록): the example documents fit
    their OpenAPI schemas, the results are the report's, and the edit names
    every item of the revision it was made from. What a worker starts from is
    of the analysis that last went through the list."""
    example = json_file(ROOT / "examples/project-checklist.json")
    checklist, edit, fault, saved = (api_validator(n) for n in ("ProjectChecklist", "ProjectChecklistEdit", "ChecklistFault", "SavedChecklist"))
    schemas = yaml_file(ROOT / "api/openapi.yaml")["components"]["schemas"]
    checked = schemas["ProjectChecklist"]["properties"]["last_analysis"]["oneOf"][1]["properties"]["items"]["items"]["properties"]
    item = json_file(ROOT / "schemas/report.schema.json")["$defs"]["analysisChecklistItem"]["properties"]
    ensure(checked["level"]["enum"] == item["level"]["enum"] and checked["test"]["enum"] == item["test"]["properties"]["result"]["enum"]
           and checked["app"]["enum"] == item["app"]["properties"]["result"]["enum"], "Checklist results are the report's")
    ensure(schemas["ChecklistItemKind"]["enum"] == item["kind"]["enum"], "Checklist kinds are the report's")

    def check(doc: dict) -> None:
        now = doc["checklist"]
        checklist.validate(now)
        edit.validate(doc["edit"])
        ids = [i["id"] for i in now["items"] + now["removed"]]
        ensure(len(ids) == len(set(ids)), "An item is in the list or taken out, once")
        ensure((now["revision"] > 0) == (now["author"] is not None) == (now["created_at"] is not None), "A saved revision has an author and a time")
        if now["author"]:
            ensure((now["author"]["run_id"] is None) == (now["author"]["kind"] == "user"), "The author is a run or a person")
        named = {i.get("id") for i in doc["edit"]["items"] + doc["edit"]["removed"]}
        ensure(doc["edit"]["revision"] == now["revision"] and set(ids) <= named, "An edit names every item of the revision it was made from")
        for f in doc["refused"]["error"]["details"]["faults"]:
            fault.validate(f)
        start = doc["saved"]
        saved.validate(start)
        ensure(start["revision"] == now["revision"] and start["earlier"]["run_id"] == now["last_analysis"]["run_id"], "A worker starts from the list and the analysis that last went through it")

    check(example)
    negatives = 0
    for name, change in (
        ("item left out of the edit", lambda d: d["edit"]["removed"].pop()),
        ("edit of an older revision", lambda d: d["edit"].update(revision=3)),
        ("item both kept and removed", lambda d: d["checklist"]["removed"][0].update(id="sign-in")),
        ("author without a kind of its own", lambda d: d["checklist"]["author"].update(kind="analysis")),
        ("revision without a time", lambda d: d["checklist"].update(created_at=None)),
        ("edit that sets the origin", lambda d: d["edit"]["items"][0].update(origin="user")),
        ("fault with a value", lambda d: d["refused"]["error"]["details"]["faults"][0].update(value="x")),
        ("kind outside the vocabulary", lambda d: d["edit"]["items"][2].update(kind="page")),
        ("what another analysis left", lambda d: d["saved"]["earlier"].update(run_id=d["checklist"]["author"]["user_id"])),
        ("a check not tried in no stage", lambda d: d["saved"]["earlier"]["not_tried"][0].update(stage="tests")),
        ("a problem that was found wrong", lambda d: d["saved"]["earlier"]["problems"][0]["verdict"].update(verdict="wrong")),
        ("a problem with another analysis's commands as its evidence", lambda d: d["saved"]["earlier"]["problems"][0]["entry"].update(evidence=["C31"])),
    ):
        bad = copy.deepcopy(example)
        change(bad)
        expect_invalid(name, check, bad)
        negatives += 1
    print(f"PASS: project checklist contracts (examples/project-checklist.json; {negatives} negative cases)")


def check_project_lifecycle_contracts() -> None:
    """Run history, archive and delete (docs/API.md#프로젝트-관리): the example
    documents fit their OpenAPI schemas, the run list is newest first, its
    times and report fields agree with each other, and the permission flags
    follow the role (deletion is the owner's alone)."""
    example = json_file(ROOT / "examples/project-lifecycle.json")
    item_validator, project_validator, deletion_validator = (api_validator(n) for n in ("RunListItem", "Project", "ProjectDeletion"))

    def instant(value: str):
        from datetime import datetime
        return datetime.fromisoformat(value.replace("Z", "+00:00"))

    def check(doc: dict) -> None:
        runs = doc["run_list"]
        ensure(set(runs) == {"items", "next_cursor"}, "Run list page is {items, next_cursor}")
        for item in runs["items"]:
            item_validator.validate(item)
            terminal = item["status"] in TERMINAL_RUN_STATUSES
            ensure((item["finished_at"] is not None) == terminal, "finished_at is set exactly for a finished run: " + item["id"])
            both = item["started_at"] is not None and item["finished_at"] is not None
            ensure((item["duration_seconds"] is not None) == both, "duration only when start and finish are known: " + item["id"])
            if both:
                ensure(item["duration_seconds"] == int((instant(item["finished_at"]) - instant(item["started_at"])).total_seconds()),
                       "duration is finished_at - started_at: " + item["id"])
            ensure(item["has_report"] == (item["report_revision"] is not None), "has_report follows report_revision: " + item["id"])
            # A skipped run analysed nothing: no snapshot, no report, and it
            # names the run whose report stands (A97).
            skipped = item["status"] == "skipped"
            ensure(("basis_run_id" in item) == skipped, "basis_run_id exactly for a skipped run: " + item["id"])
            ensure(not skipped or (item["source_revision"] is None and not item["has_report"]), "a skipped run has no snapshot or report: " + item["id"])
            ensure(item["has_report"] or item["quality_verdict"] is None, "a verdict comes only from a published report: " + item["id"])
        keys = [(instant(i["created_at"]), i["id"]) for i in runs["items"]]
        ensure(keys == sorted(keys, reverse=True), "Run list is newest first")
        project = doc["archived_project"]
        project_validator.validate(project)
        ensure(project["can_manage"] == (project["role"] in ("owner", "manager")), "can_manage follows the role")
        ensure(project.get("can_delete", False) == (project["role"] == "owner"), "Only the owner can delete")
        ensure(project["archived_at"] is not None, "An archived project carries its archive time")
        deletion = doc["deletion"]
        ensure(deletion["project_id"] == project["id"] and deletion["project_name"] == project["name"], "Deletion answers the deleted project")
        ensure(deletion["state"] == "running", "DELETE answers a deletion that has just started")
        for d in [deletion] + doc["deletions"]["items"]:
            deletion_validator.validate(d)
            # A deletion is finished only when every row and file is gone
            # (A98): completed is phase done with a finish time, and nothing
            # else has one; only a failed deletion names a failure.
            done = d["state"] == "completed"
            ensure(done == (d["phase"] == "done") == (d["finished_at"] is not None), "completed is phase done with finished_at: " + d["project_id"])
            ensure((d["state"] == "failed") == (d["failure_reason"] is not None), "a failure reason exactly for a failed deletion: " + d["project_id"])
            ensure(d["waiting_reason"] is None or d["state"] == "running", "only a running deletion waits: " + d["project_id"])
            ensure(bool(d["blocking_runs"]) == (d["waiting_reason"] == "run_recovery_required"), "blocking runs exactly while waiting for a recovery: " + d["project_id"])
            ensure(d["files_removed"] + d["files_kept"] + d["files_failed"] <= d["files_total"], "file counts within the total: " + d["project_id"])
            ensure(not done or d["files_failed"] == 0, "a completed deletion left no file: " + d["project_id"])
            ensure(d["step"] <= d["steps"], "step within the steps: " + d["project_id"])
        ensure(set(doc["deletions"]) == {"items"}, "Deletion list is {items}")

    check(example)
    negatives = 0
    for name, edit in (
        ("run list oldest first", lambda d: d["run_list"]["items"].reverse()),
        ("running run with a finish time", lambda d: d["run_list"]["items"][0].update(finished_at="2026-11-30T00:10:00Z")),
        ("duration without a start", lambda d: d["run_list"]["items"][2].update(duration_seconds=5)),
        ("duration that disagrees with the times", lambda d: d["run_list"]["items"][1].update(duration_seconds=1)),
        ("verdict without a report", lambda d: d["run_list"]["items"][0].update(quality_verdict="no_actionable_findings")),
        ("verdict outside the vocabulary", lambda d: d["run_list"]["items"][1].update(quality_verdict="passed")),
        ("report flag without a revision", lambda d: d["run_list"]["items"][0].update(has_report=True)),
        ("run row with a node path", lambda d: d["run_list"]["items"][0].update(workspace="/var/lib/codeye/data/ws-1")),
        ("manager that can delete", lambda d: d["archived_project"].update(role="manager")),
        ("deletion with a negative count", lambda d: d["deletion"].update(files_failed=-1)),
        ("deletion of another project", lambda d: d["deletion"].update(project_id="01969cc2-a4dc-7b69-bc31-0a784675c999")),
        ("completed deletion that left files", lambda d: d["deletions"]["items"][0].update(files_failed=2, files_removed=53)),
        ("finished deletion still running", lambda d: d["deletion"].update(finished_at="2026-11-30T09:00:12Z")),
        ("failed deletion without a reason", lambda d: d["deletions"]["items"][1].update(failure_reason=None)),
        ("deletion waiting on a recovery without the runs", lambda d: d["deletions"]["items"][2].update(blocking_runs=[])),
        ("deletion phase outside the vocabulary", lambda d: d["deletion"].update(phase="vacuuming")),
    ):
        bad = copy.deepcopy(example)
        edit(bad)
        expect_invalid(name, check, bad)
        negatives += 1
    print(f"PASS: project lifecycle contracts (examples/project-lifecycle.json; {negatives} negative cases)")


def check_retention_contracts() -> None:
    """Periodic retention (docs/OPERATIONS.md#보존-정리): the admin view fits
    RetentionStatus, a report sweep removed nothing, a finished sweep has an
    outcome, a sweep that did not fully succeed names its reason, and node
    sweeps name their node."""
    example = json_file(ROOT / "examples/retention.json")
    validator = api_validator("RetentionStatus")
    # The detail keys and their limit are the store's (SweepResult.valid).
    sweep_go = (ROOT / "internal/storage/postgres/retention_sweep.go").read_text(encoding="utf-8")
    detail = yaml_file(ROOT / "api/openapi.yaml")["components"]["schemas"]["RetentionSweep"]["properties"]["detail"]
    key = re.search(r"sweepDetailKey = regexp.MustCompile\(`([^`]+)`\)", sweep_go).group(1)
    limit = int(re.search(r"len\(r.Detail\) > (\d+)", sweep_go).group(1))
    ensure(detail["propertyNames"]["pattern"] == key and detail["maxProperties"] == limit, "RetentionSweep.detail key rule mismatch: OpenAPI/store")
    retention_go = (ROOT / "internal/retention/retention.go").read_text(encoding="utf-8")
    for reason in re.findall(r'\bKept\w+\s*=\s*"([a-z_]+)"', retention_go):
        ensure(reason in detail["description"], f"kept reason {reason} not documented in RetentionSweep.detail")

    def check(doc: dict) -> None:
        view = doc["retention"]
        validator.validate(view)
        sweeps = ([view["controller"]] if view["controller"] is not None else []) + view["nodes"]
        ensure(view["controller"] is None or view["controller"]["scope"] == "controller", "the controller sweep is scope controller")
        for sweep in sweeps:
            node = sweep["scope"] == "node"
            ensure(node == (sweep in view["nodes"]), "node sweeps are listed under nodes")
            ensure(node == (sweep["node_id"] is not None) == (sweep["node_name"] is not None), "a node sweep names its node")
            ensure((sweep["finished_at"] is None) == (sweep["outcome"] is None), "an outcome exactly for a finished sweep")
            ensure(sweep["mode"] == "apply" or (sweep["removed"] == 0 and sweep["removed_bytes"] == 0 and sweep["failed"] == 0),
                   "a report sweep removes nothing")
            ensure((sweep["outcome"] in (None, "succeeded")) == (sweep["reason"] is None), "a reason exactly when a sweep did not fully succeed")
        ids = [s["node_id"] for s in view["nodes"]]
        ensure(len(ids) == len(set(ids)), "one latest sweep per node")

    check(example)
    negatives = 0
    for name, edit in (
        ("report sweep that removed", lambda d: d["retention"]["controller"].update(removed=3)),
        ("node sweep without its node", lambda d: d["retention"]["nodes"][0].update(node_id=None)),
        ("partial sweep without a reason", lambda d: d["retention"]["nodes"][0].update(reason=None)),
        ("finished sweep without an outcome", lambda d: d["retention"]["controller"].update(outcome=None)),
        ("mode outside the vocabulary", lambda d: d["retention"].update(mode="always")),
        ("age under an hour", lambda d: d["retention"]["controller"].update(older_than_seconds=60)),
        ("negative queued files", lambda d: d["retention"].update(files_queued=-1)),
        ("age over 36500 days", lambda d: d["retention"]["controller"].update(older_than_seconds=3153600001)),
        ("detail key outside the rule", lambda d: d["retention"]["nodes"][0]["detail"].update({"Kept-Unknown": 1})),
        ("too many detail keys", lambda d: d["retention"]["nodes"][0]["detail"].update({f"key_{chr(97 + i // 26)}{chr(97 + i % 26)}": 1 for i in range(30)})),
    ):
        bad = copy.deepcopy(example)
        edit(bad)
        expect_invalid(name, check, bad)
        negatives += 1
    print(f"PASS: retention contracts (examples/retention.json; {negatives} negative cases)")


def check_trend_contracts() -> None:
    """Project trend (docs/REPORT.md#프로젝트-추세): the example fits OpenAPI; the reason enum is
    the Go list in check order; a point carries numbers only when the rule lets it compare; a
    failed or cancelled report never shows counts; a partial run or baseline is compared with the
    counted and left-out new entries adding up; a report that cannot be read is that point's
    reason (and its comparing point's), never the trend's failure; an answer cut by the deadline
    says partial exactly when some point is not computed; the points are newest first and their
    times agree with the run history's rules."""
    api = yaml_file(ROOT / "api/openapi.yaml")["components"]["schemas"]
    trend_go = (ROOT / "internal/history/trend.go").read_text(encoding="utf-8")
    consts = dict(re.findall(r"\b(Trend\w+)\s*=\s*\"([a-z_0-9]+)\"", trend_go))
    order = [consts[n] for n in re.findall(r"\bTrend\w+\b", re.search(r"TrendReasons = \[\]string\{([^}]*)\}", trend_go).group(1))]
    ensure(api["TrendNotComparableReason"]["enum"] == order == list(consts.values()), "Trend reason enum mismatch: OpenAPI/history (check order)")
    ensure(api["TrendPoint"]["properties"]["change"]["oneOf"][1]["properties"]["counts"]["required"] == api["ComparisonState"]["enum"],
           "Trend change counts are not the comparison states")
    validator = api_validator("ProjectTrend")
    example = json_file(ROOT / "examples/project-trend.json")

    def instant(value: str):
        from datetime import datetime
        return datetime.fromisoformat(value.replace("Z", "+00:00"))

    def check(doc: dict) -> None:
        validator.validate(doc)
        ensure(len(doc["points"]) <= doc["limit"], "More points than the limit")
        ensure(doc["partial"] == any(p["not_comparable_reason"] == "not_computed_yet" for p in doc["points"]),
               "partial exactly when some point is not computed yet")
        ids = [p["run_id"] for p in doc["points"]]
        for p in doc["points"]:
            reason, report = p["not_comparable_reason"], p["report"]
            ensure(p["comparable"] == (reason is None) == (p["change"] is not None), "comparable, reason and change disagree: " + p["run_id"])
            ensure(report is not None or reason in ("no_report", "report_unreadable", "not_computed_yet"), "No report without saying why: " + p["run_id"])
            ensure(report is None or reason not in ("no_report", "report_unreadable"), "A report on a point that says it has none: " + p["run_id"])
            if reason == "baseline_unreadable":
                ensure(p["baseline"] is not None, "baseline_unreadable without a baseline: " + p["run_id"])
            ensure(p["baseline"] is None or report is not None, "A baseline without a report: " + p["run_id"])
            if report is not None:
                ensure((report["summary"] is None) == (report["status"] in ("failed", "cancelled")), "A failed or cancelled report shows no counts; others do: " + p["run_id"])
                ensure(report["summary"] is None or report["carried_findings"] <= report["summary"]["actionable_findings"], "More problems went on than there are action items: " + p["run_id"])
            if p["comparable"]:
                ensure(report["status"] in ("completed", "partial") and p["baseline"] is not None, "Only a completed or partial run with a baseline is compared: " + p["run_id"])
                change, counts = p["change"], p["change"]["counts"]
                ensure(change["new"] + change["new_left_out"] == counts["new"], "Counted and left-out new entries are the comparison's new entries: " + p["run_id"])
            if p["baseline"] is not None and p["baseline"]["run_id"] in ids:
                base = doc["points"][ids.index(p["baseline"]["run_id"])]
                if base["report"] is None:
                    ensure(base["not_comparable_reason"] in ("report_unreadable", "not_computed_yet"), "A baseline without a report: " + p["run_id"])
                    ensure(base["not_comparable_reason"] != "report_unreadable" or reason in ("baseline_unreadable", "not_computed_yet"),
                           "A point compared with an unreadable report: " + p["run_id"])
                else:
                    ensure(base["report"]["status"] == p["baseline"]["status"], "The baseline status is its report's: " + p["run_id"])
            if reason in ("no_baseline",):
                ensure(p["baseline"] is None, "no_baseline with a baseline: " + p["run_id"])
            if report is not None and report["status"] in ("completed", "partial") and p["baseline"] is not None:
                ensure(reason in (None, "fingerprint_scheme_differs", "baseline_unreadable", "not_computed_yet"),
                       "A published run with a baseline is compared unless the schemes differ, the baseline cannot be read or time ran out: " + p["run_id"])
            if p["baseline"] is not None and p["baseline"]["run_id"] in ids:
                ensure(ids.index(p["baseline"]["run_id"]) > ids.index(p["run_id"]), "A baseline is an earlier run: " + p["run_id"])
            terminal = p["status"] in TERMINAL_RUN_STATUSES
            ensure((p["finished_at"] is not None) == terminal, "finished_at is set exactly for a finished run: " + p["run_id"])
            both = p["started_at"] is not None and p["finished_at"] is not None
            ensure((p["duration_seconds"] is not None) == both, "duration only when start and finish are known: " + p["run_id"])
            if both:
                ensure(p["duration_seconds"] == int((instant(p["finished_at"]) - instant(p["started_at"])).total_seconds()), "duration is finished_at - started_at: " + p["run_id"])
        keys = [(instant(p["created_at"]), p["run_id"]) for p in doc["points"]]
        ensure(keys == sorted(keys, reverse=True), "Trend points are newest first")

    check(example)
    negatives = 0
    for name, edit in (
        ("points oldest first", lambda d: d["points"].reverse()),
        ("failed run with counts", lambda d: d["points"][5]["report"].update(summary={"total_findings": 0, "actionable_findings": 0, "pending_candidates": 0, "refuted_findings": 0, "hidden_findings": 0})),
        ("partial run without counts", lambda d: d["points"][4]["report"].update(summary=None)),
        ("compared without a baseline", lambda d: d["points"][4].update(comparable=True, not_comparable_reason=None, change={"counts": {"new": 0, "persisting": 0, "changed": 0, "absent_unverified": 0, "resolved_observed": 0}, "new": 0, "new_left_out": 0})),
        ("partial baseline withheld", lambda d: d["points"][2].update(comparable=False, not_comparable_reason="no_baseline", change=None)),
        ("numbers with a reason", lambda d: d["points"][1].update(not_comparable_reason="no_baseline")),
        ("baseline status that is not its report's", lambda d: d["points"][2]["baseline"].update(status="completed")),
        ("failed run compared", lambda d: d["points"][5].update(comparable=True, not_comparable_reason=None, change={"counts": {"new": 0, "persisting": 0, "changed": 0, "absent_unverified": 0, "resolved_observed": 0}, "new": 0, "new_left_out": 0})),
        ("reason outside the list", lambda d: d["points"][2].update(not_comparable_reason="looks_better")),
        ("no report but a reason other than no_report", lambda d: d["points"][0].update(not_comparable_reason="report_failed")),
        ("more problems that went on than action items", lambda d: d["points"][1]["report"].update(carried_findings=5)),
        ("counted new that disagrees with the comparison", lambda d: d["points"][1]["change"].update(new=2)),
        ("baseline that is a later run", lambda d: d["points"][2].update(baseline={"run_id": d["points"][1]["run_id"], "revision": 1, "status": "completed"})),
        ("duration that disagrees with the times", lambda d: d["points"][1].update(duration_seconds=1)),
        ("point with model text", lambda d: d["points"][1].update(title="코드가 좋아졌습니다")),
        ("unreadable report with its counts", lambda d: d["points"][7].update(report=copy.deepcopy(d["points"][6]["report"]))),
        ("compared with an unreadable report", lambda d: d["points"][6].update(comparable=True, not_comparable_reason=None, change=copy.deepcopy(d["points"][1]["change"]))),
        ("baseline_unreadable without a baseline", lambda d: d["points"][4].update(not_comparable_reason="baseline_unreadable")),
        ("not computed but not partial", lambda d: d["points"][6].update(not_comparable_reason="not_computed_yet")),
        ("partial with every point computed", lambda d: d.update(partial=True)),
    ):
        bad = copy.deepcopy(example)
        edit(bad)
        expect_invalid(name, check, bad)
        negatives += 1
    print(f"PASS: project trend contracts (examples/project-trend.json; {negatives} negative cases)")


def check_shared_service_contracts() -> None:
    """Shared platform source access and per-user analysis options."""
    example = json_file(ROOT / "examples/shared-service.json")
    setup, settings, root, provider, error = (api_validator(n) for n in ("Setup", "ServiceSettings", "AdminSourceRoot", "AdminProvider", "Error"))

    def check(doc: dict) -> None:
        for key in ("setup_member", "setup_member_after"):
            s = doc[key]
            setup.validate(s)
            path = s["available"]["local_path"]
            ensure(path["available"] and path["reason"] is None and s["readable_folders"] == [],
                   "Local path registration follows service account permissions without exposing server folder lists")
            for tool in (s["tools"] or {}).get("tools", []):
                ensure(s["is_admin"] or not {"path", "hint", "source"} & set(tool), "A user who is not an administrator sees no tool path or hint")
            langs = s.get("project_languages")
            ensure(langs is None or langs == sorted(set(langs)) and "any" not in langs,
                   "Project languages are sorted, distinct and name languages (not the cross-language group)")
            built = s["available"]["build_scripts"]
            ensure(built["available"] or s["analysis_defaults"]["local"]["run_build_scripts"] is False,
                   "A switch that is off must also turn the default off")
        error.validate(doc["folder_refusal"])
        refusal = doc["folder_refusal"]["error"]
        ensure(refusal["code"] == "FOLDER_NOT_READABLE" and "details" not in refusal,
               "A refused path reports the permission failure without exposing server folders")
        settings.validate(doc["settings"])
        ensure(doc["settings"]["service_origin"] in [a["origin"] for a in doc["settings"]["service_addresses"]],
               "The address to share is one the service answers on")
        for r in doc["settings"]["self_recovery"]["recoveries"] if doc["settings"]["self_recovery"] else []:
            ensure((r["outcome"] == "recovered") == ("running_again_at" in r),
                   "Only a recovery that brought every process back has a time the service ran again")
        recs = (doc["settings"]["self_recovery"] or {}).get("recoveries", [])
        ensure([r["noticed_at"] for r in recs] == sorted((r["noticed_at"] for r in recs), reverse=True), "Recoveries are newest first")
        error.validate(doc["host_refusal"])
        refused = doc["host_refusal"]["error"]
        details = refused.get("details", {})
        ensure(refused["code"] == "HOST_REJECTED" and details.get("accepted_origins") and details.get("add_command", "").startswith("codeye up ")
               and details["add_command"] in refused["message"] and details.get("host", "") in refused["message"],
               "A refused address is told which addresses work and the command that adds it")
        root.validate(doc["source_root"])
        provider.validate(doc["provider"])


    check(example)
    negatives = 0
    for name, edit in (
        ("setup with a mode", lambda d: d["setup_member"].update(mode="server")),
        ("connection that answers the token", lambda d: d["setup_member"]["github_connections"][0].update(token="ghp_example-token")),
        ("path gated by a grant", lambda d: d["setup_member"]["available"]["local_path"].update(available=False, reason="no_allowed_folder")),
        ("tool path shown to a user", lambda d: d["setup_member"]["tools"]["tools"][0].update(path="/usr/bin/go")),
        ("reason outside the vocabulary", lambda d: d["setup_member"]["available"]["build_scripts"].update(reason="server_mode")),
        ("project languages out of order", lambda d: d["setup_member_after"].update(project_languages=["python", "go"])),
        ("project language in capitals", lambda d: d["setup_member_after"].update(project_languages=["Go"])),
        ("cross-language group as a language", lambda d: d["setup_member_after"].update(project_languages=["any", "go"])),
        ("settings without the service address", lambda d: d["settings"].pop("service_origin")),
        ("settings without the address list", lambda d: d["settings"].pop("service_addresses")),
        ("address of an unknown kind", lambda d: d["settings"]["service_addresses"][0].update(kind="docker")),
        ("settings without the certificate", lambda d: d["settings"].pop("tls")),
        ("certificate with its content", lambda d: d["settings"]["tls"].update(pem="-----BEGIN CERTIFICATE-----")),
        ("settings without the recovery record", lambda d: d["settings"].pop("self_recovery")),
        ("failed recovery shown as running again", lambda d: d["settings"]["self_recovery"]["recoveries"][0].update(running_again_at="2026-12-10T05:01:02Z")),
        ("recovery of an unknown outcome", lambda d: d["settings"]["self_recovery"]["recoveries"][0].update(outcome="ok")),
        ("recoveries oldest first", lambda d: d["settings"]["self_recovery"]["recoveries"].reverse()),
        ("recovery that found nothing", lambda d: d["settings"]["self_recovery"]["recoveries"][0].update(found=[])),
        ("refused address without the command", lambda d: d["host_refusal"]["error"]["details"].pop("add_command")),
        ("refusal with server folders", lambda d: d["folder_refusal"]["error"].update(details={"readable_folders": ["/srv/private"]})),
        ("provider of another kind", lambda d: d["provider"].update(kind="gitlab")),
    ):
        bad = copy.deepcopy(example)
        edit(bad)
        expect_invalid(name, check, bad)
        negatives += 1
    print(f"PASS: shared service contracts (examples/shared-service.json; {negatives} negative cases)")


def resolve_pointer(document, pointer: str):
    if not pointer:
        return document
    ensure(pointer.startswith("/"), "Unsupported reference fragment: " + pointer)
    value = document
    for token in pointer[1:].split("/"):
        token = token.replace("~1", "/").replace("~0", "~")
        value = value[int(token)] if isinstance(value, list) else value[token]
    return value


def load_document(path: Path):
    return json_file(path) if path.suffix == ".json" else yaml_file(path)


def resolve_ref(file: Path, reference: str):
    target, fragment = urldefrag(reference)
    ensure(not re.match(r"https?://", target), "Unexpected remote $ref: " + reference)
    target_file = within_root(file.parent / unquote(target)) if target else file
    ensure(target_file.is_file(), "Missing referenced file: " + str(target_file))
    return resolve_pointer(load_document(target_file), unquote(fragment))


def check_openapi(file: Path) -> int:
    document = yaml_file(file)
    ensure(document["openapi"] == "3.1.0", "Unexpected OpenAPI version")
    refs = 0
    def walk(value):
        nonlocal refs
        if isinstance(value, dict):
            if "$ref" in value:
                resolve_ref(file, value["$ref"])
                refs += 1
            for child in value.values():
                walk(child)
        elif isinstance(value, list):
            for child in value:
                walk(child)
    walk(document)
    operation_ids = set()
    methods = {"get", "put", "post", "delete", "patch", "options", "head", "trace"}
    for route, item in document["paths"].items():
        needed = set(re.findall(r"\{([^}]+)\}", route))
        for method, operation in item.items():
            if method not in methods:
                continue
            op_id = operation["operationId"]
            ensure(op_id not in operation_ids, "Duplicate operationId")
            operation_ids.add(op_id)
            parameters = item.get("parameters", []) + operation.get("parameters", [])
            parameters = [resolve_ref(file, p["$ref"]) if "$ref" in p else p for p in parameters]
            path_parameters = {p["name"] for p in parameters if p.get("in") == "path" and p.get("required")}
            ensure(needed == path_parameters, "Path parameter mismatch: " + route)
            ensure(bool(operation.get("responses")), "Missing responses: " + op_id)
    body = document["paths"]["/api/v1/admin/runtime-paths"]["patch"]["requestBody"]["content"]["application/json"]
    validator = Draft202012Validator({**body["schema"], "components": document["components"]})
    validator.validate(body["example"])
    for paths in ({}, {"other": ""}, {"python": None}):
        ensure(not validator.is_valid({"paths": paths}), "Invalid runtime path patch allowed")
    choices, change = (document["components"]["schemas"][n] for n in ("AnalysisChoices", "AnalysisChoicesPatch"))
    ensure(set(change["properties"]) == set(choices["properties"]), "A change of the analysis choices names every choice of the whole set")
    validator = Draft202012Validator(change)
    validator.validate(change["example"])
    for body in ({}, {"other": True}, {"run_build_scripts": None}, {"inline_comment_limit": 51}):
        ensure(not validator.is_valid(body), "Invalid change of the analysis choices allowed")
    return refs


def check_doctor_operations(validator, example) -> None:
    """The doctor operations section (docs/OPERATIONS.md#codeye-doctor) is optional and closed."""
    ensure("operations" in example, "Doctor example lacks the operations section")
    base = copy.deepcopy(example)
    del base["operations"]
    validator.validate(base)
    cases = []
    bad = copy.deepcopy(example)
    bad["operations"]["storage"][1].update(status="over_limit", limit_bytes=None)
    cases.append(("over limit without a limit", bad))
    bad = copy.deepcopy(example)
    bad["operations"]["storage"][0].update(status="unmeasured")
    cases.append(("unmeasured with bytes", bad))
    bad = copy.deepcopy(example)
    bad["operations"]["storage"][4]["enforcement"] = "claim_refusal_node_heartbeat"
    cases.append(("artifacts enforced by heartbeat", bad))
    bad = copy.deepcopy(example)
    bad["operations"]["storage"][4]["area"] = "logs"
    cases.append(("missing storage area", bad))
    bad = copy.deepcopy(example)
    bad["operations"]["storage"][0]["database_url"] = "postgresql://x"
    cases.append(("extra storage field", bad))
    bad = copy.deepcopy(example)
    bad["operations"]["backup"].update(status="none")
    cases.append(("absent backup with a set", bad))
    bad = copy.deepcopy(example)
    bad["operations"]["processes"]["issues"] = ["stale_record"]
    cases.append(("consistent with issues", bad))
    bad = copy.deepcopy(example)
    bad["operations"]["processes"].update(status="inconsistent")
    cases.append(("inconsistent without issues", bad))
    bad = copy.deepcopy(example)
    bad["operations"]["processes"]["controller"] = "alive"
    cases.append(("unknown process state", bad))
    bad = copy.deepcopy(example)
    bad["tools"][0]["path"] = "/home/user/.local/bin/go"
    cases.append(("tool path in the doctor report", bad))
    # The OpenCode section (docs/OPERATIONS.md#opencode-판-고정): a missing key
    # says why, a found one says where from, and the copy is closed.
    bad = copy.deepcopy(example)
    bad["operations"]["opencode"]["credential"] = {"state": "missing", "provider": "anthropic"}
    cases.append(("a missing model key without a reason", bad))
    bad = copy.deepcopy(example)
    bad["operations"]["opencode"]["credential"]["api_key"] = "x"
    cases.append(("a model key in the report", bad))
    bad = copy.deepcopy(example)
    bad["operations"]["opencode"]["credential"]["reason"] = "opencode_store_not_read"
    cases.append(("a found model key with a missing-key reason", bad))
    # A shared OpenCode login (agent.model.opencode_login) is its own state: CODEYE
    # never read the key, so it is neither found nor missing.
    shared = copy.deepcopy(example)
    shared["operations"]["opencode"]["credential"] = {"state": "opencode_login", "provider": "anthropic", "login": "store"}
    validator.validate(shared)
    shared["operations"]["opencode"]["credential"]["login"] = "home"
    validator.validate(shared)
    bad = copy.deepcopy(shared)
    del bad["operations"]["opencode"]["credential"]["login"]
    cases.append(("a shared login without its mode", bad))
    bad = copy.deepcopy(shared)
    bad["operations"]["opencode"]["credential"]["login"] = "managed"
    cases.append(("a shared login named managed", bad))
    bad = copy.deepcopy(shared)
    bad["operations"]["opencode"]["credential"]["source"] = "opencode_auth"
    cases.append(("a shared login with a key source", bad))
    bad = copy.deepcopy(example)
    bad["operations"]["opencode"]["credential"]["login"] = "store"
    cases.append(("a found model key with a login mode", bad))
    bad = copy.deepcopy(example)
    bad["operations"]["opencode"]["copy"].update(status="unused")
    cases.append(("an unused copy without a reason", bad))
    bad = copy.deepcopy(example)
    bad["operations"]["opencode"]["copy"].update(status="none")
    cases.append(("no copy with a copy path", bad))
    bad = copy.deepcopy(example)
    bad["operations"]["retired_settings"] = []
    cases.append(("an empty list of retired settings", bad))
    bad = copy.deepcopy(example)
    bad["operations"]["retired_settings"] = ["agent.model.relay_file=/abs/path"]
    cases.append(("a retired setting with its value", bad))
    bad = copy.deepcopy(example)
    bad["checks"] = [c for c in bad["checks"] if c["id"] != "database"] + [{"id": "model", "status": "unverified", "reason": "adapter_contract_pending"}]
    cases.append(("a check that is no longer reported", bad))
    # The offline readiness section (docs/OPERATIONS.md#오프라인-준비-점검) is optional and closed.
    ensure("offline" in example, "Doctor example lacks the offline readiness section")
    base = copy.deepcopy(example)
    del base["offline"]
    validator.validate(base)
    bad = copy.deepcopy(example)
    bad["offline"]["destinations"][1]["value"] = "sum.golang.org"
    cases.append(("a destination of origin none with a value", bad))
    bad = copy.deepcopy(example)
    del bad["offline"]["destinations"][0]["value"]
    cases.append(("a configured destination without a value", bad))
    bad = copy.deepcopy(example)
    bad["offline"]["destinations"][0]["value"] = "https://user:token@mirror.corp.example/go"
    cases.append(("a destination carrying a credential", bad))
    bad = copy.deepcopy(example)
    bad["offline"]["ca_bundle"]["path"] = "/etc/pki/ca.pem"
    cases.append(("a CA bundle path in the report", bad))
    bad = copy.deepcopy(example)
    bad["offline"]["ca_bundle"] = {"status": "unavailable"}
    cases.append(("an unavailable bundle without a reason", bad))
    bad = copy.deepcopy(example)
    bad["offline"]["languages"][0]["missing"] = ["staticcheck"]
    cases.append(("a ready language with something missing", bad))
    bad = copy.deepcopy(example)
    bad["offline"]["languages"][1]["missing"] = []
    cases.append(("a partial language with nothing missing", bad))
    bad = copy.deepcopy(example)
    bad["offline"]["postgres"]["programs"].pop()
    cases.append(("a PostgreSQL program left out", bad))
    for name, data in cases:
        expect_invalid(name, validator.validate, data)


def check_tools_contract(validator, example) -> None:
    """The tool detection document (docs/ANALYZERS.md#도구-찾기) matches the Go tool list
    and ties each status to the fields it needs."""
    names = [t["name"] for t in example["tools"]]
    go = (ROOT / "internal/toolfind/detect.go").read_text(encoding="utf-8")
    declared = re.findall(r'^\t"([a-z-]+)":\s+\{kind', go, re.M)
    # The package managers of the dependency fetch keep their specs in their own file.
    managers = (ROOT / "internal/toolfind/managers.go").read_text(encoding="utf-8")
    declared += re.findall(r'^\t"([a-z-]+)":\s+\{kind', managers, re.M)
    ensure(sorted(names) == sorted(declared), "tools example and toolfind specs list different tools")
    cases = []
    bad = copy.deepcopy(example)
    bad["tools"][0]["status"] = "not_found"
    cases.append(("not found with a path", bad))
    bad = copy.deepcopy(example)
    del bad["tools"][0]["path"]
    cases.append(("found without a path", bad))
    bad = copy.deepcopy(example)
    bad["tools"][0]["path"] = "bin/go"
    cases.append(("relative tool path", bad))
    bad = copy.deepcopy(example)
    bad["tools"] = bad["tools"][1:]
    cases.append(("missing tool entry", bad))
    bad = copy.deepcopy(example)
    next(t for t in bad["tools"] if t["status"] == "unusable").pop("hint")
    cases.append(("unusable without a hint", bad))
    bad = copy.deepcopy(example)
    bad["tools"][0]["notes"] = ["other"]
    cases.append(("unknown note", bad))
    for name, data in cases:
        expect_invalid(name, validator.validate, data)
