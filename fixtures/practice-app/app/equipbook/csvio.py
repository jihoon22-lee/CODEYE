"""CSV 가져오기와 내보내기."""

import csv
import io

from . import items
from .bookings import STATUS_LABELS
from .db import transaction
from .errors import ServiceError, ValidationError

ITEM_COLUMNS = ("code", "name", "category", "location", "quantity", "note")
REQUIRED_COLUMNS = ("code", "name", "category", "quantity")
BOOKING_COLUMNS = (
    "id",
    "item_code",
    "item_name",
    "user_name",
    "start_date",
    "end_date",
    "quantity",
    "status",
    "purpose",
)

_ESCAPED = tuple("=+-@'")


def _escape(value):
    """엑셀이 수식으로 읽는 글자로 시작하면 작은따옴표를 앞에 붙인다."""
    text = str(value)
    return "'" + text if text.startswith(_ESCAPED) else text


def _unescape(value):
    """_escape가 붙인 작은따옴표를 뗀다."""
    if isinstance(value, str) and value.startswith("'") and value[1:].startswith(_ESCAPED):
        return value[1:]
    return value


def _write(columns, rows):
    buffer = io.StringIO()
    writer = csv.writer(buffer)
    writer.writerow(columns)
    for row in rows:
        writer.writerow([_escape(row[column]) for column in columns])
    return buffer.getvalue().encode("utf-8-sig")


def export_items(db):
    return _write(ITEM_COLUMNS, db.execute("SELECT * FROM items ORDER BY code"))


def export_bookings(rows):
    return _write(BOOKING_COLUMNS, [{**dict(row), "status": STATUS_LABELS[row["status"]]} for row in rows])


def import_items(db, raw):
    """장비 CSV를 읽어 저장하고 (새로 만든 수, 고친 수)를 돌려준다."""
    try:
        text = raw.decode("utf-8")
    except UnicodeDecodeError:
        raise ValidationError("CSV 파일을 UTF-8로 저장한 뒤 다시 올리세요.") from None
    reader = csv.DictReader(io.StringIO(text, newline=""))
    created = updated = 0
    try:
        missing = [column for column in REQUIRED_COLUMNS if column not in (reader.fieldnames or [])]
        if missing:
            raise ValidationError(f"필요한 열이 없습니다: {', '.join(missing)}")
        for row in reader:
            try:
                values = items.parse_row({column: _unescape(row.get(column)) for column in ITEM_COLUMNS})
            except ServiceError as error:
                raise ValidationError(f"{reader.line_num}번째 줄: {error.message}") from None
            with transaction(db):
                if items.save(db, values):
                    created += 1
                else:
                    updated += 1
    except csv.Error as error:
        raise ValidationError(f"{reader.line_num}번째 줄을 CSV로 읽을 수 없습니다: {error}") from None
    return created, updated
