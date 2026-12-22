from click.testing import CliRunner
from conftest import book, day

from equipbook import cli, jobs, timeutil


def test_overdue_notice_is_sent_once_a_day(database):
    database.execute(
        """
        INSERT INTO bookings (item_id, user_id, start_date, end_date, quantity, status, created_at)
        VALUES (1, 2, ?, ?, 1, 'out', ?)
        """,
        (day(-5), day(-1), timeutil.now_text()),
    )
    database.commit()
    assert jobs.notify_overdue(database, timeutil.today()) == 1
    assert jobs.notify_overdue(database, timeutil.today()) == 0
    assert database.execute("SELECT COUNT(*) FROM notices WHERE user_id = 2").fetchone()[0] == 1


def test_monthly_report_counts_days(manager, member, database):
    created = book(member, 1, 1, 2, quantity=2).get_json()
    database.execute(
        "UPDATE bookings SET start_date = '2030-05-10', end_date = '2030-05-12' WHERE id = ?", (created["id"],)
    )
    database.commit()
    page = manager.get("/admin/reports?month=2030-05").text
    assert "<td>카메라</td><td>1</td><td>6</td>" in page
    assert "이 달에는 예약이 없습니다" in manager.get("/admin/reports?month=2030-07").text


def test_commands_prepare_database_and_user(tmp_path, monkeypatch):
    monkeypatch.setenv("DATA_DIR", str(tmp_path / "data"))
    runner = CliRunner()
    arguments = ["create-user", "desk", "--name", "관리자", "--role", "manager", "--password", "long-enough"]
    assert "먼저" in runner.invoke(cli.main, arguments).output
    assert runner.invoke(cli.main, ["init-db"]).exit_code == 0
    assert runner.invoke(cli.main, arguments).exit_code == 0
    assert "이미 있는 아이디" in runner.invoke(cli.main, arguments).output
