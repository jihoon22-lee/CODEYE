"""둘러보기용 자료."""

from pathlib import Path

from . import auth, csvio, events, timeutil
from .db import transaction

USERS = [
    ("manager", "관리자", "내선 100", "manager"),
    ("member1", "회원 가", "내선 201", "member"),
    ("member2", "회원 나", "내선 202", "member"),
]

ITEMS_FILE = Path(__file__).with_name("demo_items.csv")

# (장비 코드, 아이디, 오늘부터 시작일까지, 오늘부터 종료일까지, 수량, 용도, 상태)
BOOKINGS = [
    ("CA-001", "member1", -20, -17, 1, "행사 촬영", "returned"),
    ("NB-002", "member2", -12, -10, 2, "교육 진행", "returned"),
    ("AU-003", "member1", -6, -2, 1, "인터뷰 녹음", "out"),
    ("CA-006", "member2", -1, 2, 2, "제품 사진", "out"),
    ("CA-002", "member1", 3, 5, 1, "홍보 영상", "reserved"),
    ("TL-001", "member2", 4, 4, 1, "선반 설치", "reserved"),
    ("NB-001", "member2", 7, 12, 1, "영상 편집", "reserved"),
]

STEPS = {
    "reserved": ["create"],
    "out": ["create", "checkout"],
    "returned": ["create", "checkout", "return"],
}


def load(db):
    users = {
        username: auth.create_user(db, username, name, contact, role, f"{username}-demo")
        for username, name, contact, role in USERS
    }
    csvio.import_items(db, ITEMS_FILE.read_bytes())
    today = timeutil.today()
    with transaction(db):
        for code, username, start, end, quantity, purpose, status in BOOKINGS:
            first, last = timeutil.shift_day(today, start).isoformat(), timeutil.shift_day(today, end).isoformat()
            cursor = db.execute(
                """
                INSERT INTO bookings (item_id, user_id, start_date, end_date, quantity, purpose, status, created_at)
                SELECT id, ?, ?, ?, ?, ?, ?, ? FROM items WHERE code = ?
                """,
                (users[username], first, last, quantity, purpose, status, timeutil.now_text(), code),
            )
            for step in STEPS[status]:
                events.add(db, cursor.lastrowid, users[username if step == "create" else "manager"], step)
