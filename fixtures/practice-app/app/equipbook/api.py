"""JSON API. 응답 형식은 docs/API.md에 있다."""

from flask import Blueprint, abort, current_app, g, jsonify, request

from . import auth, availability, bookings, items, timeutil
from .db import get_db
from .errors import ValidationError
from .validation import clean_text, positive_int

bp = Blueprint("api", __name__)

OPEN_ENDPOINTS = {"api.health", "api.login"}
PAGE_SIZE = 50
MAX_AVAILABILITY_DAYS = 62


@bp.before_request
def check_request():
    if request.method in ("POST", "PATCH") and not request.is_json:
        return jsonify(error="Content-Type은 application/json이어야 합니다."), 415
    if g.user is None and request.endpoint not in OPEN_ENDPOINTS:
        return jsonify(error="로그인이 필요합니다."), 401
    return None


def _body():
    body = request.get_json(silent=True)
    if not isinstance(body, dict):
        raise ValidationError("JSON 객체를 보내야 합니다.")
    return body


def _period(source, start_key="start_date", end_key="end_date"):
    return timeutil.parse_date(source.get(start_key), "시작일"), timeutil.parse_date(source.get(end_key), "종료일")


def _require_manager():
    if not auth.is_manager():
        abort(403)


def _item_json(item):
    fields = ("id", "code", "name", "category", "location", "quantity", "note")
    return {field: item[field] for field in fields}


def _booking_json(booking):
    return {
        "id": booking["id"],
        "item": {"id": booking["item_id"], "code": booking["item_code"], "name": booking["item_name"]},
        "user": {"id": booking["user_id"], "name": booking["user_name"], "contact": booking["user_contact"]},
        "start_date": booking["start_date"],
        "end_date": booking["end_date"],
        "quantity": booking["quantity"],
        "purpose": booking["purpose"],
        "status": booking["status"],
        "created_at": booking["created_at"],
    }


@bp.get("/health")
def health():
    get_db().execute("SELECT 1").fetchone()
    return jsonify(status="ok")


@bp.post("/login")
def login():
    body = _body()
    username = clean_text(body.get("username"), "username", 50, required=True)
    password = body.get("password")
    if not isinstance(password, str):
        raise ValidationError("password 값을 입력하세요.")
    user = auth.authenticate(get_db(), username, password)
    if user is None:
        return jsonify(error="아이디나 비밀번호가 맞지 않거나 잠시 잠긴 계정입니다."), 401
    auth.sign_in(user)
    return jsonify(id=user["id"], name=user["name"], role=user["role"])


@bp.get("/items")
def list_items():
    page = max(1, request.args.get("page", 1, type=int))
    rows, total = items.search(
        get_db(),
        q=request.args.get("q", "").strip(),
        category=request.args.get("category", ""),
        sort=request.args.get("sort") or "code",
        limit=PAGE_SIZE,
        offset=(page - 1) * PAGE_SIZE,
    )
    return jsonify(items=[_item_json(row) for row in rows], total=total, page=page)


@bp.get("/items/<int:item_id>/availability")
def item_availability(item_id):
    start, end = _period(request.args, "from", "to")
    if not 0 <= (end - start).days < MAX_AVAILABILITY_DAYS:
        raise ValidationError(f"조회 기간은 1일 이상 {MAX_AVAILABILITY_DAYS}일 이하여야 합니다.")
    item = items.get(get_db(), item_id)
    free = availability.daily_free(get_db(), item, start, end)
    return jsonify(
        item_id=item_id,
        min_free=min(free.values()),
        days=[{"date": day.isoformat(), "free": count} for day, count in free.items()],
    )


@bp.post("/items/<int:item_id>/waitlist")
def join_waitlist(item_id):
    start, end = _period(_body())
    current_app.extensions["waitlist"].add(
        get_db(), item_id, g.user["id"], start, end, current_app.config["MAX_BOOKING_DAYS"]
    )
    return jsonify(item_id=item_id, start_date=start.isoformat(), end_date=end.isoformat()), 201


@bp.get("/bookings")
def list_bookings():
    user_id = None if auth.is_manager() else g.user["id"]
    rows = bookings.search(get_db(), user_id=user_id, status=request.args.get("status", ""), limit=100)
    return jsonify(bookings=[_booking_json(row) for row in rows])


@bp.post("/bookings")
def create_booking():
    body = _body()
    item_id = positive_int(body.get("item_id"), "item_id", limit=10**9)
    start, end = _period(body)
    booking = bookings.create(
        get_db(),
        g.user,
        item_id,
        start,
        end,
        positive_int(body.get("quantity", 1), "quantity"),
        clean_text(body.get("purpose"), "purpose", 200),
        current_app.config["MAX_BOOKING_DAYS"],
    )
    return jsonify(_booking_json(booking)), 201


@bp.get("/bookings/<int:booking_id>")
def show_booking(booking_id):
    return jsonify(_booking_json(bookings.get(get_db(), booking_id)))


@bp.patch("/bookings/<int:booking_id>")
def change_booking(booking_id):
    booking = bookings.get_for(get_db(), booking_id, g.user)
    start, end = _period(_body())
    changed = bookings.change_period(
        get_db(), booking["id"], g.user, start, end, current_app.config["MAX_BOOKING_DAYS"]
    )
    return jsonify(_booking_json(changed))


@bp.post("/bookings/<int:booking_id>/cancel")
def cancel_booking(booking_id):
    booking = bookings.get_for(get_db(), booking_id, g.user)
    cancelled = bookings.cancel(get_db(), booking, g.user, current_app.extensions["waitlist"])
    return jsonify(_booking_json(cancelled))


@bp.post("/bookings/<int:booking_id>/checkout")
def check_out_booking(booking_id):
    _require_manager()
    booking = bookings.get(get_db(), booking_id)
    return jsonify(_booking_json(bookings.check_out(get_db(), booking, g.user)))


@bp.post("/bookings/<int:booking_id>/return")
def return_booking(booking_id):
    _require_manager()
    booking = bookings.get(get_db(), booking_id)
    return jsonify(_booking_json(bookings.take_back(get_db(), booking, g.user)))
