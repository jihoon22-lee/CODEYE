"""로그인, 역할 확인, 폼 위조 방지."""

import functools
import hmac
import secrets
import time

from flask import abort, g, redirect, request, session, url_for
from werkzeug.security import check_password_hash, generate_password_hash

from .db import get_db, transaction

MAX_FAILURES = 5
LOCK_SECONDS = 300
MIN_PASSWORD_LENGTH = 8

# 없는 아이디로 로그인해도 같은 시간이 걸리게 한다.
_UNKNOWN_USER_HASH = generate_password_hash(secrets.token_hex(16))


def create_user(db, username, name, contact, role, password):
    with transaction(db):
        cursor = db.execute(
            "INSERT INTO users (username, name, contact, role, password_hash) VALUES (?, ?, ?, ?, ?)",
            (username, name, contact, role, generate_password_hash(password)),
        )
    return cursor.lastrowid


def authenticate(db, username, password):
    """맞으면 사용자 행을, 틀리거나 잠긴 계정이면 None을 돌려준다."""
    user = db.execute("SELECT * FROM users WHERE username = ?", (username,)).fetchone()
    matched = check_password_hash(user["password_hash"] if user else _UNKNOWN_USER_HASH, password)
    if user is None:
        return None
    with transaction(db):
        locked_until = db.execute("SELECT locked_until FROM users WHERE id = ?", (user["id"],)).fetchone()[0]
        if locked_until > time.time():
            return None
        if matched:
            db.execute("UPDATE users SET failed_count = 0 WHERE id = ?", (user["id"],))
            return user
        db.execute("UPDATE users SET failed_count = failed_count + 1 WHERE id = ?", (user["id"],))
        db.execute(
            "UPDATE users SET failed_count = 0, locked_until = ? WHERE id = ? AND failed_count >= ?",
            (time.time() + LOCK_SECONDS, user["id"], MAX_FAILURES),
        )
    return None


def sign_in(user):
    session.clear()
    session["user_id"] = user["id"]
    session.permanent = True


def load_user():
    g.user = None
    user_id = session.get("user_id")
    if user_id is not None:
        g.user = (
            get_db().execute("SELECT id, username, name, contact, role FROM users WHERE id = ?", (user_id,)).fetchone()
        )


def csrf_token():
    if "csrf" not in session:
        session["csrf"] = secrets.token_urlsafe(32)
    return session["csrf"]


def check_csrf():
    """HTML 폼을 확인한다. API는 JSON 본문만 받으므로 다른 사이트의 폼으로는 부를 수 없다."""
    if request.method != "POST" or request.path.startswith("/api/"):
        return None
    if g.user is None and request.endpoint != "web.login":
        return redirect(url_for("web.login"))
    expected = session.get("csrf", "")
    given = request.form.get("csrf_token", "")
    if not expected or not hmac.compare_digest(expected.encode(), given.encode()):
        abort(400, "화면이 오래되었습니다. 새로 고친 뒤 다시 시도하세요.")
    return None


def is_manager():
    return g.user is not None and g.user["role"] == "manager"


def login_required(view):
    @functools.wraps(view)
    def wrapped(*args, **kwargs):
        if g.user is None:
            return redirect(url_for("web.login"))
        return view(*args, **kwargs)

    return wrapped


def manager_required(view):
    @functools.wraps(view)
    @login_required
    def wrapped(*args, **kwargs):
        if not is_manager():
            abort(403)
        return view(*args, **kwargs)

    return wrapped
