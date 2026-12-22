"""장비 조회와 저장."""

import re

from .db import transaction
from .errors import NotFound, ValidationError
from .validation import clean_text, positive_int

CATEGORIES = ("촬영", "노트북", "음향", "공구", "기타")
CODE_PATTERN = re.compile(r"[A-Z]{2,4}-[0-9]{3,4}")


def get(db, item_id):
    item = db.execute("SELECT * FROM items WHERE id = ?", (item_id,)).fetchone()
    if item is None:
        raise NotFound("장비를 찾을 수 없습니다.")
    return item


def search(db, q="", category="", sort="code", limit=50, offset=0):
    """조건에 맞는 장비와 전체 건수를 돌려준다."""
    where, params = ["1 = 1"], []
    if q:
        pattern = "%" + re.sub(r"([\\%_])", r"\\\1", q) + "%"
        where.append("(name LIKE ? ESCAPE '\\' OR code LIKE ? ESCAPE '\\')")
        params += [pattern, pattern]
    if category:
        where.append("category = ?")
        params.append(category)
    clause = " AND ".join(where)
    total = db.execute(f"SELECT COUNT(*) FROM items WHERE {clause}", params).fetchone()[0]
    rows = db.execute(
        f"SELECT * FROM items WHERE {clause} ORDER BY {sort}, id LIMIT ? OFFSET ?",
        [*params, limit, offset],
    ).fetchall()
    return rows, total


def parse_row(row):
    """CSV 한 줄을 저장할 값으로 바꾼다."""
    code = clean_text(row.get("code"), "code", 20, required=True).upper()
    if CODE_PATTERN.fullmatch(code) is None:
        raise ValidationError("code 값은 CA-001처럼 영문 2~4자, 붙임표, 숫자 3~4자여야 합니다.")
    category = clean_text(row.get("category"), "category", 20, required=True)
    if category not in CATEGORIES:
        raise ValidationError(f"category 값은 {', '.join(CATEGORIES)} 가운데 하나여야 합니다.")
    return {
        "code": code,
        "name": clean_text(row.get("name"), "name", 60, required=True),
        "category": category,
        "location": clean_text(row.get("location"), "location", 60),
        "quantity": positive_int(row.get("quantity"), "quantity"),
        "note": clean_text(row.get("note"), "note", 200),
    }


def save(db, values):
    """같은 코드가 있으면 고치고 없으면 새로 만든다. 새로 만들었으면 True를 돌려준다."""
    found = db.execute("SELECT id FROM items WHERE code = ?", (values["code"],)).fetchone()
    db.execute(
        """
        INSERT INTO items (code, name, category, location, quantity, note)
        VALUES (:code, :name, :category, :location, :quantity, :note)
        ON CONFLICT (code) DO UPDATE SET
            name = excluded.name, category = excluded.category, location = excluded.location,
            quantity = excluded.quantity, note = excluded.note
        """,
        values,
    )
    return found is None


def set_manual(db, item_id, filename):
    with transaction(db):
        db.execute("UPDATE items SET manual_file = ? WHERE id = ?", (filename, item_id))
