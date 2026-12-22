"""예약 이력."""

from . import timeutil

LABELS = {
    "create": "예약",
    "change": "기간 변경",
    "cancel": "취소",
    "checkout": "대여",
    "return": "반납",
}


def add(db, booking_id, actor_id, action, detail=""):
    db.execute(
        "INSERT INTO booking_events (booking_id, actor_id, action, detail, created_at) VALUES (?, ?, ?, ?, ?)",
        (booking_id, actor_id, action, detail, timeutil.now_text()),
    )


def for_booking(db, booking_id):
    return db.execute(
        """
        SELECT e.action, e.detail, e.created_at, u.name AS actor_name
        FROM booking_events e JOIN users u ON u.id = e.actor_id
        WHERE e.booking_id = ? ORDER BY e.id
        """,
        (booking_id,),
    ).fetchall()


def latest(db, booking_id):
    return db.execute(
        "SELECT action, created_at FROM booking_events WHERE booking_id = ? ORDER BY id DESC LIMIT 1",
        (booking_id,),
    ).fetchone()
