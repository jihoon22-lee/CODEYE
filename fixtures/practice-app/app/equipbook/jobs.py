"""정기 작업."""

import logging
import threading

from . import notices, timeutil
from .db import connect, transaction

log = logging.getLogger(__name__)


def notify_overdue(db, today):
    """반납 기한이 지난 예약의 대여자에게 알린다. 오늘 이미 알린 예약은 건너뛴다."""
    rows = db.execute(
        """
        SELECT b.id, b.user_id, b.end_date, i.name AS item_name
        FROM bookings b JOIN items i ON i.id = b.item_id
        WHERE b.status = 'out' AND b.end_date < ? AND (b.notified_on IS NULL OR b.notified_on < ?)
        """,
        (today.isoformat(), today.isoformat()),
    ).fetchall()
    if not rows:
        return 0
    with transaction(db):
        for row in rows:
            notices.add(db, row["user_id"], f"{row['item_name']}: 반납 기한({row['end_date']})이 지났습니다.")
    db.executemany("UPDATE bookings SET notified_on = ? WHERE id = ?", [(today.isoformat(), row["id"]) for row in rows])
    return len(rows)


def run_once(database):
    db = connect(database)
    try:
        notified = notify_overdue(db, timeutil.today())
    finally:
        db.close()
    log.info("정기 작업: 기한 지남 알림 %d건", notified)
    return notified


class JobRunner:
    """서버가 떠 있는 동안 정해진 간격으로 정기 작업을 돌린다."""

    def __init__(self, database, interval):
        self._database = database
        self._interval = interval
        self._stop = threading.Event()
        self._thread = threading.Thread(target=self._loop, name="jobs", daemon=True)

    def start(self):
        self._thread.start()

    def stop(self):
        self._stop.set()
        self._thread.join(timeout=5)

    def _loop(self):
        while True:
            try:
                run_once(self._database)
            except Exception:
                log.exception("정기 작업에 실패했습니다. 다음 차례에 다시 합니다.")
            if self._stop.wait(self._interval):
                return
