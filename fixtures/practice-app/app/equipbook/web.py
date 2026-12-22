"""HTML 화면."""

from flask import (
    Blueprint,
    Response,
    current_app,
    flash,
    g,
    redirect,
    render_template,
    request,
    send_file,
    session,
    url_for,
)

from . import auth, availability, bookings, csvio, events, items, manuals, notices, reports, timeutil
from .db import get_db, transaction
from .errors import ServiceError, ValidationError

bp = Blueprint("web", __name__)

PAGE_SIZE = 10
SORTS = {"code": "코드순", "name": "이름순", "quantity": "수량순"}


def _waitlist():
    return current_app.extensions["waitlist"]


def _optional_date(name, label):
    value = request.args.get(name, "").strip()
    return timeutil.parse_date(value, label) if value else None


def _csv_response(content, filename):
    return Response(
        content,
        content_type="text/csv; charset=utf-8",
        headers={"Content-Disposition": f"attachment; filename={filename}"},
    )


@bp.route("/login", methods=["GET", "POST"])
def login():
    if g.user is not None:
        return redirect(url_for("web.home"))
    if request.method == "POST":
        username = request.form.get("username", "").strip()
        user = auth.authenticate(get_db(), username, request.form.get("password", ""))
        if user is not None:
            auth.sign_in(user)
            return redirect(url_for("web.home"))
        flash("아이디나 비밀번호가 맞지 않거나 잠시 잠긴 계정입니다.")
    return render_template("login.html")


@bp.post("/logout")
def logout():
    session.clear()
    return redirect(url_for("web.login"))


@bp.get("/")
@auth.login_required
def home():
    db = get_db()
    waiting = [(items.get(db, entry.item_id), entry) for entry in _waitlist().for_user(g.user["id"])]
    return render_template(
        "home.html",
        bookings=bookings.search(db, user_id=g.user["id"], limit=50),
        notices=notices.recent(db, g.user["id"]),
        waiting=waiting,
        today=timeutil.today().isoformat(),
    )


@bp.post("/notices/read")
@auth.login_required
def read_notices():
    with transaction(get_db()):
        notices.mark_all_read(get_db(), g.user["id"])
    return redirect(url_for("web.home"))


@bp.get("/items")
@auth.login_required
def item_list():
    q = request.args.get("q", "").strip()
    category = request.args.get("category", "")
    sort = request.args.get("sort", "code")
    if sort not in SORTS:
        sort = "code"
    page = min(max(1, request.args.get("page", 1, type=int)), 10_000)
    rows, total = items.search(
        get_db(),
        q=q,
        category=category,
        sort=sort,
        limit=PAGE_SIZE,
        offset=(page - 1) * PAGE_SIZE,
    )
    pages = max(1, -(-total // PAGE_SIZE))
    if page > pages:
        return redirect(url_for("web.item_list", q=q, category=category, sort=sort, page=pages))
    return render_template(
        "items.html",
        items=rows,
        total=total,
        page=page,
        pages=pages,
        q=q,
        category=category,
        sort=sort,
        categories=items.CATEGORIES,
        sorts=SORTS,
    )


@bp.get("/items.csv")
@auth.manager_required
def export_items():
    return _csv_response(csvio.export_items(get_db()), "items.csv")


@bp.post("/items/import")
@auth.manager_required
def import_items():
    upload = request.files.get("file")
    if upload is None or not upload.filename:
        flash("올릴 CSV 파일을 고르세요.")
        return redirect(url_for("web.item_list"))
    try:
        created, updated = csvio.import_items(get_db(), upload.read())
        flash(f"장비 {created}건을 새로 만들고 {updated}건을 고쳤습니다.")
    except ServiceError as error:
        flash(error.message)
    return redirect(url_for("web.item_list"))


@bp.get("/items/<int:item_id>")
@auth.login_required
def item_detail(item_id):
    item = items.get(get_db(), item_id)
    first, following = timeutil.month_range(request.args.get("month", ""))
    days = availability.daily_free(get_db(), item, first, timeutil.shift_day(following, -1))
    return render_template(
        "item.html",
        item=item,
        days=days,
        blanks=(first.weekday() + 1) % 7,
        month=first.strftime("%Y-%m"),
        previous_month=timeutil.shift_month(first, -1).strftime("%Y-%m"),
        next_month=following.strftime("%Y-%m"),
        today=timeutil.today().isoformat(),
        max_days=current_app.config["MAX_BOOKING_DAYS"],
    )


@bp.post("/items/<int:item_id>/manual")
@auth.manager_required
def upload_manual(item_id):
    item = items.get(get_db(), item_id)
    upload = request.files.get("file")
    if upload is None or not upload.filename:
        raise ValidationError("올릴 설명서 파일을 고르세요.")
    items.set_manual(get_db(), item_id, manuals.save(current_app.config["MANUAL_DIR"], item, upload))
    flash("설명서를 올렸습니다.")
    return redirect(url_for("web.item_detail", item_id=item_id))


@bp.get("/manuals/<path:name>")
@auth.login_required
def download_manual(name):
    return send_file(manuals.locate(current_app.config["MANUAL_DIR"], name), as_attachment=True)


@bp.get("/bookings/<int:booking_id>")
@auth.login_required
def booking_detail(booking_id):
    booking = bookings.get_for(get_db(), booking_id, g.user)
    return render_template(
        "booking.html",
        booking=booking,
        history=events.for_booking(get_db(), booking_id),
        today=timeutil.today().isoformat(),
    )


@bp.post("/bookings/<int:booking_id>/period")
@auth.login_required
def change_period(booking_id):
    booking = bookings.get_for(get_db(), booking_id, g.user)
    try:
        start = timeutil.parse_date(request.form.get("start_date"), "시작일")
        end = timeutil.parse_date(request.form.get("end_date"), "종료일")
        bookings.change_period(get_db(), booking["id"], g.user, start, end, current_app.config["MAX_BOOKING_DAYS"])
        flash("기간을 바꿨습니다.")
    except ServiceError as error:
        flash(error.message)
    return redirect(url_for("web.booking_detail", booking_id=booking_id))


@bp.post("/bookings/<int:booking_id>/cancel")
@auth.login_required
def cancel_booking(booking_id):
    booking = bookings.get_for(get_db(), booking_id, g.user)
    if booking["status"] != "reserved":
        flash("대여 전 예약만 취소할 수 있습니다.")
    else:
        bookings.cancel(get_db(), booking, g.user, _waitlist())
        flash("예약을 취소했습니다.")
    return redirect(url_for("web.booking_detail", booking_id=booking_id))


@bp.post("/bookings/<int:booking_id>/checkout")
@auth.manager_required
def check_out_booking(booking_id):
    return _handle_desk(booking_id, bookings.check_out, "대여 처리했습니다.")


@bp.post("/bookings/<int:booking_id>/return")
@auth.manager_required
def return_booking(booking_id):
    return _handle_desk(booking_id, bookings.take_back, "반납 처리했습니다.")


def _handle_desk(booking_id, action, message):
    try:
        action(get_db(), bookings.get(get_db(), booking_id), g.user)
        flash(message)
    except ServiceError as error:
        flash(error.message)
    return redirect(url_for("web.booking_detail", booking_id=booking_id))


@bp.get("/admin/bookings")
@auth.manager_required
def admin_bookings():
    db = get_db()
    status = request.args.get("status", "")
    start = _optional_date("from", "시작일")
    end = _optional_date("to", "종료일")
    rows = [
        {**dict(booking), "last_event": events.latest(db, booking["id"])}
        for booking in bookings.search(db, status=status, start=start, end=end)
    ]
    return render_template(
        "admin_bookings.html", bookings=rows, status=status, start=start, end=end, today=timeutil.today().isoformat()
    )


@bp.get("/admin/bookings.csv")
@auth.manager_required
def export_bookings():
    rows = bookings.search(get_db(), status=request.args.get("status", ""))
    return _csv_response(csvio.export_bookings(rows), "bookings.csv")


@bp.get("/admin/reports")
@auth.manager_required
def monthly_report():
    first, usage = reports.monthly_usage(get_db(), request.args.get("month", ""))
    return render_template("report.html", usage=usage, month=first.strftime("%Y-%m"))
