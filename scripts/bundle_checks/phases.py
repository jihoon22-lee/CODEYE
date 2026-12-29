"""Ordered projections of the detailed records, without schema dependencies."""

PHASES = {
    "understanding": ("environment", "documents"),
    "preparation": ("build", "static_analysis"),
    "structure": ("structure",),
    "analysis": ("checklist", "code_review", "conformance", "recheck"),
    "qa": ("test", "app", "load"),
    "report": ("summary",),
}


def phase_results(stages):
    status = {s["id"]: s["status"] for s in stages}
    phases = []
    for key, records in PHASES.items():
        values = {status[k] for k in records} - {"not_applicable"}
        result = "partial" if len(values) > 1 else next(iter(values), "not_applicable")
        phases.append({"id": key, "status": result})
    return phases
