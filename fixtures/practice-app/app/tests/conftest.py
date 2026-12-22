from datetime import timedelta

import pytest

from equipbook import auth, create_app, db, items, timeutil

ITEMS = [
    ("CA-001", "카메라", "촬영", 2),
    ("CA-002", "삼각대", "촬영", 1),
    ("AU-001", "마이크 100%", "음향", 3),
]


def day(offset):
    return (timeutil.today() + timedelta(days=offset)).isoformat()


@pytest.fixture
def app(tmp_path, monkeypatch):
    monkeypatch.delenv("SECRET_KEY", raising=False)
    app = create_app(
        {
            "TESTING": True,
            "DATA_DIR": str(tmp_path),
            "SESSION_MINUTES": 30,
            "MAX_BOOKING_DAYS": 14,
            "COOKIE_SECURE": False,
        }
    )
    db.init_db(app.config["DATABASE"])
    return app


@pytest.fixture
def database(app):
    connection = db.connect(app.config["DATABASE"])
    for username, name, role in [
        ("manager", "관리자", "manager"),
        ("member1", "회원 가", "member"),
        ("member2", "회원 나", "member"),
    ]:
        auth.create_user(connection, username, name, "", role, f"{username}-test")
    with db.transaction(connection):
        for code, name, category, quantity in ITEMS:
            values = {"code": code, "name": name, "category": category, "quantity": quantity}
            items.save(connection, {**values, "location": "", "note": ""})
    yield connection
    connection.close()


@pytest.fixture
def sign_in(app, database):
    def _sign_in(username):
        client = app.test_client()
        response = client.post("/api/login", json={"username": username, "password": f"{username}-test"})
        assert response.status_code == 200
        return client

    return _sign_in


@pytest.fixture
def member(sign_in):
    return sign_in("member1")


@pytest.fixture
def manager(sign_in):
    return sign_in("manager")


def submit(client, url, **data):
    """화면의 폼처럼 위조 방지 값을 함께 보낸다."""
    with client.session_transaction() as session:
        session["csrf"] = "test"
    return client.post(url, data={"csrf_token": "test", **data}, follow_redirects=True)


def book(client, item_id, start, end, quantity=1, **extra):
    payload = {"item_id": item_id, "start_date": day(start), "end_date": day(end), "quantity": quantity, **extra}
    return client.post("/api/bookings", json=payload)
