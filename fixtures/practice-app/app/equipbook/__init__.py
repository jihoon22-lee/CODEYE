"""공용 장비 예약 서비스."""

from datetime import timedelta
from pathlib import Path

from flask import Flask, g, jsonify, render_template, request
from werkzeug.exceptions import HTTPException

from . import api, auth, bookings, config, db, events, notices, web
from .errors import ServiceError
from .waitlist import Waitlist

SECURITY_HEADERS = {
    "Content-Security-Policy": "default-src 'self'; frame-ancestors 'none'; form-action 'self'",
    "X-Content-Type-Options": "nosniff",
    "X-Frame-Options": "DENY",
    "Referrer-Policy": "same-origin",
}


def create_app(settings=None):
    settings = settings or config.load_settings()
    app = Flask(__name__)
    app.config.update(settings)
    app.config.update(
        DATABASE=config.database_path(settings),
        MANUAL_DIR=str(Path(settings["DATA_DIR"]) / "manuals"),
        SECRET_KEY=config.secret_key(settings["DATA_DIR"]),
        MAX_CONTENT_LENGTH=5 * 1024 * 1024 + 64 * 1024,  # 파일 5MB와 폼의 다른 칸
        PERMANENT_SESSION_LIFETIME=timedelta(minutes=settings["SESSION_MINUTES"]),
        SESSION_COOKIE_SAMESITE="Lax",
        SESSION_COOKIE_SECURE=settings["COOKIE_SECURE"],
    )
    app.json.ensure_ascii = False
    Path(app.config["MANUAL_DIR"]).mkdir(exist_ok=True)
    app.extensions["waitlist"] = Waitlist()

    app.before_request(auth.load_user)
    app.before_request(auth.check_csrf)
    app.after_request(_set_headers)
    app.teardown_appcontext(db.close_db)
    app.register_blueprint(web.bp)
    app.register_blueprint(api.bp, url_prefix="/api")

    app.register_error_handler(ServiceError, lambda error: _error(error.status, error.message))
    app.register_error_handler(HTTPException, _http_error)
    for unusable in (OverflowError, UnicodeEncodeError):
        app.register_error_handler(unusable, lambda _: _error(400, "처리할 수 없는 값이 들어 있습니다."))

    app.jinja_env.globals.update(
        csrf_token=auth.csrf_token,
        is_manager=auth.is_manager,
        STATUS_LABELS=bookings.STATUS_LABELS,
        EVENT_LABELS=events.LABELS,
    )
    app.context_processor(_unread_notices)
    return app


def _unread_notices():
    user = g.get("user")
    return {"unread": notices.unread_count(db.get_db(), user["id"]) if user else 0}


def _set_headers(response):
    response.headers.update(SECURITY_HEADERS)
    if request.endpoint != "static":
        response.headers["Cache-Control"] = "no-store"
    return response


def _http_error(error):
    messages = {
        403: "이 화면을 볼 권한이 없습니다.",
        404: "찾는 화면이 없습니다.",
        405: "지원하지 않는 요청 방식입니다.",
        413: "파일은 5MB까지 올릴 수 있습니다.",
        500: "서버에서 오류가 났습니다. 잠시 뒤 다시 시도하세요.",
    }
    if error.code is None or error.code < 400:
        return error
    return _error(error.code, messages.get(error.code, error.description))


def _error(status, message):
    if request.path.startswith("/api/"):
        return jsonify(error=message), status
    return render_template("error.html", status=status, message=message), status
