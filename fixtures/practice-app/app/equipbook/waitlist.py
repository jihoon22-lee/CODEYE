"""빈자리 알림 신청."""

import threading
from dataclasses import dataclass
from datetime import date

from . import availability, items, notices, timeutil
from .db import transaction
from .errors import Conflict, ValidationError


@dataclass(frozen=True)
class Waiting:
    item_id: int
    user_id: int
    start: date
    end: date


def check_period(start, end, max_days):
    """빈자리 알림을 받을 기간이 올바른지 본다."""
    today = timeutil.today()
    if start < today:
        raise ValidationError("이미 지난 날짜입니다.")
    if start > end:
        raise ValidationError("시작일이 종료일보다 늦습니다.")
    length = (end - start).days
    if length >= max_days:
        raise ValidationError(f"{max_days}일이 넘는 기간은 신청할 수 없습니다.")


class Waitlist:
    def __init__(self):
        self._lock = threading.Lock()
        self._entries = []

    def add(self, db, item_id, user_id, start, end, max_days):
        check_period(start, end, max_days)
        item = items.get(db, item_id)
        entry = Waiting(item_id, user_id, start, end)
        with transaction(db):  # 확인과 신청 사이에 취소가 끼어들지 않게 한다.
            if availability.free_units(db, item, start, end) > 0:
                raise Conflict("지금 예약할 수 있는 기간입니다.")
            with self._lock:
                self._drop_past()
                if entry not in self._entries:
                    self._entries.append(entry)

    def for_user(self, user_id):
        with self._lock:
            self._drop_past()
            return [entry for entry in self._entries if entry.user_id == user_id]

    def notify(self, db, item_id, start, end):
        """start~end가 비었을 때 겹치는 기간을 기다리던 사람에게 알리고 신청을 지운다."""
        item = items.get(db, item_id)
        with self._lock:
            self._drop_past()
            waiting = [e for e in self._entries if e.item_id == item_id and e.start <= end and e.end >= start]
            for entry in waiting:
                if availability.free_units(db, item, entry.start, entry.end) > 0:
                    body = f"{item['name']}: {entry.start} ~ {entry.end}에 빈자리가 생겼습니다."
                    notices.add(db, entry.user_id, body)
                    self._entries.remove(entry)

    def _drop_past(self):
        today = timeutil.today()
        self._entries = [entry for entry in self._entries if entry.end >= today]
