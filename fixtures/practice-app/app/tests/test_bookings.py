from conftest import book, day, submit


def test_booking_is_created(member):
    response = book(member, 1, 1, 3, purpose="행사")
    assert response.status_code == 201
    created = response.get_json()
    assert created["status"] == "reserved"
    assert "행사" in member.get(f"/bookings/{created['id']}").text


def test_booking_reduces_free_units_on_both_ends(member):
    book(member, 1, 2, 3)
    body = member.get(f"/api/items/1/availability?from={day(1)}&to={day(4)}").get_json()
    assert [entry["free"] for entry in body["days"]] == [2, 1, 1, 2]
    assert body["min_free"] == 1


def test_booking_over_free_units_is_refused(member):
    book(member, 2, 1, 2)
    response = book(member, 2, 2, 4)
    assert response.status_code == 409
    assert "0개" in response.get_json()["error"]


def test_period_rules(member):
    assert book(member, 1, 1, 14).status_code == 201
    assert book(member, 1, 1, 15).status_code == 400
    assert book(member, 1, -1, 1).status_code == 400
    assert book(member, 1, 3, 2).status_code == 400


def test_quantity_must_be_positive(member):
    for quantity in (0, -1, 1.5, True, "x"):
        assert book(member, 1, 1, 2, quantity=quantity).status_code == 400


def test_period_can_be_changed(member):
    created = book(member, 2, 1, 2).get_json()
    page = submit(member, f"/bookings/{created['id']}/period", start_date=day(10), end_date=day(11))
    assert "기간을 바꿨습니다" in page.text
    assert day(11) in page.text


def test_booking_can_be_cancelled(member):
    created = book(member, 2, 1, 2).get_json()
    page = submit(member, f"/bookings/{created['id']}/cancel")
    assert "예약을 취소했습니다" in page.text
    assert book(member, 2, 1, 2).status_code == 201


def test_other_members_booking_screen_is_hidden(member, sign_in):
    created = book(member, 1, 1, 2).get_json()
    assert sign_in("member2").get(f"/bookings/{created['id']}").status_code == 404


def test_waiting_member_is_told_when_booking_is_cancelled(member, sign_in):
    created = book(member, 2, 5, 6).get_json()
    other = sign_in("member2")
    period = {"start_date": day(6), "end_date": day(7)}
    assert other.post("/api/items/2/waitlist", json=period).status_code == 201
    submit(member, f"/bookings/{created['id']}/cancel")
    assert "빈자리가 생겼습니다" in other.get("/").text
