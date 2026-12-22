import csv
import io

from conftest import book, submit

from equipbook import csvio


def upload(client, text):
    return submit(client, "/items/import", file=(io.BytesIO(text.encode()), "items.csv"))


def test_import_creates_and_updates(manager, database):
    page = upload(manager, "code,name,category,quantity\nCA-001,새 카메라,촬영,5\nTL-001,드릴,공구,2\n")
    assert "1건을 새로 만들고 1건을 고쳤습니다" in page.text
    row = database.execute("SELECT name, quantity FROM items WHERE code = 'CA-001'").fetchone()
    assert tuple(row) == ("새 카메라", 5)


def test_import_reports_line_of_wrong_value(manager):
    page = upload(manager, "code,name,category,quantity\nTL-001,드릴,공구,많음\n")
    assert "2번째 줄" in page.text


def test_import_reports_missing_column(manager):
    assert "필요한 열이 없습니다: quantity" in upload(manager, "code,name,category\nTL-001,드릴,공구\n").text


def test_formula_cells_are_quoted():
    assert csvio._escape("=1+1") == "'=1+1"
    assert csvio._unescape("'=1+1") == "=1+1"
    assert csvio._unescape("'평범한 글") == "'평범한 글"


def test_booking_export_follows_status(manager, member):
    created = book(member, 1, 1, 2).get_json()
    book(member, 1, 3, 4)
    submit(member, f"/bookings/{created['id']}/cancel")
    content = manager.get("/admin/bookings.csv?status=reserved").data.decode("utf-8-sig")
    rows = list(csv.DictReader(io.StringIO(content)))
    assert [row["status"] for row in rows] == ["예약"]
