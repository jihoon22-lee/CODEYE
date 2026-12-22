"""사용자에게 보이는 알림."""

from . import timeutil


def add(db, user_id, body):
    db.execute(
        "INSERT INTO notices (user_id, body, created_at) VALUES (?, ?, ?)",
        (user_id, body, timeutil.now_text()),
    )


def recent(db, user_id, limit=20):
    return db.execute("SELECT * FROM notices WHERE user_id = ? ORDER BY id DESC LIMIT ?", (user_id, limit)).fetchall()


def unread_count(db, user_id):
    return db.execute("SELECT COUNT(*) FROM notices WHERE user_id = ? AND read_at IS NULL", (user_id,)).fetchone()[0]


def mark_all_read(db, user_id):
    db.execute("UPDATE notices SET read_at = ? WHERE user_id = ? AND read_at IS NULL", (timeutil.now_text(), user_id))
