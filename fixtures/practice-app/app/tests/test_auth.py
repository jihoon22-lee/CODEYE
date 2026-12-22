from conftest import submit


def test_login_opens_home(app, database):
    client = app.test_client()
    response = submit(client, "/login", username="member1", password="member1-test")
    assert "내 예약" in response.text
    assert "회원 가" in response.text


def test_account_is_locked_after_five_failures(app, database):
    client = app.test_client()
    for _ in range(5):
        client.post("/api/login", json={"username": "member1", "password": "wrong"})
    response = client.post("/api/login", json={"username": "member1", "password": "member1-test"})
    assert response.status_code == 401


def test_anonymous_user_is_sent_to_login(app, database):
    client = app.test_client()
    assert client.get("/").headers["Location"] == "/login"
    assert client.get("/api/items").status_code == 401


def test_form_without_token_is_refused(member):
    assert member.post("/notices/read").status_code == 400


def test_member_cannot_open_manager_screens(member):
    for url in ("/admin/bookings", "/admin/bookings.csv", "/admin/reports", "/items.csv"):
        assert member.get(url).status_code == 403
