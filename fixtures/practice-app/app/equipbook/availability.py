"""날짜별 남은 수량 계산."""

from datetime import date

from . import timeutil


def daily_free(db, item, start, end):
    """start부터 end까지 날짜마다 남은 수량을 돌려준다. 시작일과 종료일도 사용하는 날이다."""
    rows = db.execute(
        """
        SELECT start_date, end_date, quantity, status FROM bookings
        WHERE item_id = ? AND status IN ('reserved', 'out')
          AND start_date <= ? AND (end_date >= ? OR status = 'out')
        """,
        (item["id"], end.isoformat(), start.isoformat()),
    ).fetchall()
    today = timeutil.today()
    used = dict.fromkeys(timeutil.each_day(start, end), 0)
    for row in rows:
        first = date.fromisoformat(row["start_date"])
        last = date.fromisoformat(row["end_date"])
        if row["status"] == "out" and last < today:
            last = today  # 기한이 지나도 돌아오지 않은 장비는 오늘까지 나가 있는 것으로 센다.
        for day in timeutil.each_day(max(first, start), min(last, end)):
            used[day] += row["quantity"]
    return {day: max(0, item["quantity"] - count) for day, count in used.items()}


def free_units(db, item, start, end):
    """기간 내내 빌릴 수 있는 수량, 곧 남은 수량이 가장 적은 날의 값을 돌려준다."""
    return min(daily_free(db, item, start, end).values())
