"""예약 규칙."""

from datetime import date

from . import availability, events, items, timeutil
from .db import transaction
from .errors import Conflict, NotFound, ValidationError

STATUS_LABELS = {"reserved": "예약", "out": "대여 중", "returned": "반납", "cancelled": "취소"}

_SELECT = """
    SELECT b.*, i.code AS item_code, i.name AS item_name, u.name AS user_name, u.contact AS user_contact
    FROM bookings b JOIN items i ON i.id = b.item_id JOIN users u ON u.id = b.user_id
"""


def validate_period(start, end, max_days):
    """예약할 기간이 올바른지 본다."""
    if end < start:
        raise ValidationError("종료일은 시작일보다 빠를 수 없습니다.")
    if start < timeutil.today():
        raise ValidationError("지난 날짜는 예약할 수 없습니다.")
    if (end - start).days + 1 > max_days:
        raise ValidationError(f"한 번에 최대 {max_days}일까지 예약할 수 있습니다.")


def get(db, booking_id):
    booking = db.execute(_SELECT + " WHERE b.id = ?", (booking_id,)).fetchone()
    if booking is None:
        raise NotFound("예약을 찾을 수 없습니다.")
    return booking


def get_for(db, booking_id, user):
    """예약한 사람과 관리자에게만 예약을 돌려준다."""
    booking = get(db, booking_id)
    if booking["user_id"] != user["id"] and user["role"] != "manager":
        raise NotFound("예약을 찾을 수 없습니다.")
    return booking


def search(db, user_id=None, status="", start=None, end=None, limit=-1):
    """조건에 맞는 예약을 최근 시작일부터 돌려준다. 기간은 하루라도 겹치면 포함한다."""
    if status and status not in STATUS_LABELS:
        raise ValidationError("알 수 없는 예약 상태입니다.")
    where, params = ["1 = 1"], []
    if user_id is not None:
        where.append("b.user_id = ?")
        params.append(user_id)
    if status:
        where.append("b.status = ?")
        params.append(status)
    if start is not None:
        where.append("b.end_date >= ?")
        params.append(start.isoformat())
    if end is not None:
        where.append("b.start_date <= ?")
        params.append(end.isoformat())
    return db.execute(
        f"{_SELECT} WHERE {' AND '.join(where)} ORDER BY b.start_date DESC, b.id DESC LIMIT ?", [*params, limit]
    ).fetchall()


def _require_free(db, item, start, end, quantity):
    free = availability.free_units(db, item, start, end)
    if quantity > free:
        raise Conflict(f"이 기간에 남은 수량은 {free}개입니다.")


def create(db, user, item_id, start, end, quantity, purpose, max_days):
    validate_period(start, end, max_days)
    item = items.get(db, item_id)
    _require_free(db, item, start, end, quantity)
    with transaction(db):
        cursor = db.execute(
            """
            INSERT INTO bookings (item_id, user_id, start_date, end_date, quantity, purpose, created_at)
            VALUES (?, ?, ?, ?, ?, ?, ?)
            """,
            (item_id, user["id"], start.isoformat(), end.isoformat(), quantity, purpose, timeutil.now_text()),
        )
        events.add(db, cursor.lastrowid, user["id"], "create", f"{start} ~ {end}, {quantity}개")
    return get(db, cursor.lastrowid)


def change_period(db, booking_id, actor, start, end, max_days):
    """대여 전 예약의 기간을 바꾼다."""
    validate_period(start, end, max_days)
    with transaction(db):
        booking = get(db, booking_id)
        if booking["status"] != "reserved":
            raise Conflict("대여 전 예약만 기간을 바꿀 수 있습니다.")
        item = items.get(db, booking["item_id"])
        _require_free(db, item, start, end, booking["quantity"])
        db.execute(
            "UPDATE bookings SET start_date = ?, end_date = ? WHERE id = ?",
            (start.isoformat(), end.isoformat(), booking_id),
        )
        events.add(db, booking_id, actor["id"], "change", f"{start} ~ {end}")
    return get(db, booking_id)


def cancel(db, booking, actor, waitlist):
    with transaction(db):
        db.execute("UPDATE bookings SET status = 'cancelled' WHERE id = ?", (booking["id"],))
        events.add(db, booking["id"], actor["id"], "cancel")
        waitlist.notify(
            db,
            booking["item_id"],
            date.fromisoformat(booking["start_date"]),
            date.fromisoformat(booking["end_date"]),
        )
    return get(db, booking["id"])


def check_out(db, booking, actor):
    if not booking["start_date"] <= timeutil.today().isoformat() <= booking["end_date"]:
        raise Conflict("예약 기간에만 대여 처리할 수 있습니다.")
    return _move(db, booking["id"], actor, "reserved", "out", "checkout")


def take_back(db, booking, actor):
    return _move(db, booking["id"], actor, "out", "returned", "return")


def _move(db, booking_id, actor, expected, status, action):
    with transaction(db):
        changed = db.execute(
            "UPDATE bookings SET status = ? WHERE id = ? AND status = ?", (status, booking_id, expected)
        ).rowcount
        if changed != 1:
            raise Conflict(f"'{STATUS_LABELS[expected]}' 상태의 예약이 아닙니다.")
        events.add(db, booking_id, actor["id"], action)
    return get(db, booking_id)
