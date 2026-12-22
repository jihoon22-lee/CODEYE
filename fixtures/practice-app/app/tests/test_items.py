import io

from conftest import submit


def test_search_by_name_and_category(member):
    found = member.get("/api/items?q=카메라").get_json()
    assert [item["code"] for item in found["items"]] == ["CA-001"]
    found = member.get("/api/items?category=촬영").get_json()
    assert found["total"] == 2
    assert member.get("/api/items?q=%25").get_json()["total"] == 1


def test_item_screen_shows_requested_month(member):
    page = member.get("/items/1?month=2030-12").text
    assert "month=2030-11" in page
    assert "month=2031-01" in page
    assert member.get("/items/1?month=2030-13").status_code == 400


def test_manual_can_be_uploaded_and_downloaded(manager, member):
    page = submit(manager, "/items/1/manual", file=(io.BytesIO("사용 방법".encode()), "manual.txt"))
    assert "CA-001.txt" in page.text
    assert member.get("/manuals/CA-001.txt").data.decode() == "사용 방법"
