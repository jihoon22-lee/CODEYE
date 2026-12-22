"""월별 사용 현황."""

from datetime import date

from . import timeutil


def monthly_usage(db, month):
    """그 달에 예약이 있었던 장비마다 예약 건수와 사용 일수(수량 x 일)를 센다."""
    first, last = timeutil.month_range(month)
    rows = db.execute(
        """
        SELECT i.id, i.code, i.name, b.start_date, b.end_date, b.quantity
        FROM bookings b JOIN items i ON i.id = b.item_id
        WHERE b.status <> 'cancelled' AND b.start_date <= ? AND b.end_date >= ?
        """,
        (last.isoformat(), first.isoformat()),
    )
    usage = {}
    for row in rows:
        entry = usage.setdefault(row["id"], {"code": row["code"], "name": row["name"], "bookings": 0, "days": 0})
        start = max(date.fromisoformat(row["start_date"]), first)
        end = min(date.fromisoformat(row["end_date"]), last)
        entry["bookings"] += 1
        entry["days"] += ((end - start).days + 1) * row["quantity"]
    return first, sorted(usage.values(), key=lambda entry: (-entry["days"], entry["code"]))
