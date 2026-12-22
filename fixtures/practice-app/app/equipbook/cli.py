"""운영 명령."""

import logging
import signal
import sqlite3
import sys
from pathlib import Path

import click
import waitress

from . import auth, config, create_app, csvio, demo, jobs
from .db import connect, init_db, is_initialized
from .errors import ServiceError


def _settings():
    try:
        return config.load_settings()
    except config.ConfigError as error:
        raise click.ClickException(str(error)) from None


def _ready_database():
    path = config.database_path(_settings())
    if not is_initialized(path):
        raise click.ClickException("DB가 없습니다. 먼저 'python -m equipbook init-db'를 실행하세요.")
    return path


@click.group()
def main():
    """공용 장비 예약 서비스."""


@main.command("init-db")
def init_db_command():
    """DB를 만든다. 이미 있으면 데이터를 그대로 둔다."""
    path = config.database_path(_settings())
    init_db(path)
    click.echo(f"DB를 준비했습니다: {path}")


@main.command("seed-demo")
def seed_demo():
    """둘러보기용 계정, 장비, 예약을 넣는다. 사용자가 없는 DB에서만 동작한다."""
    db = connect(_ready_database())
    try:
        if db.execute("SELECT 1 FROM users LIMIT 1").fetchone():
            raise click.ClickException("이미 사용자가 있는 DB에는 둘러보기 자료를 넣지 않습니다.")
        demo.load(db)
    finally:
        db.close()
    click.echo("둘러보기 자료를 넣었습니다. 계정은 README를 보세요.")


@main.command("create-user")
@click.argument("username")
@click.option("--name", required=True, help="화면에 보일 이름")
@click.option("--contact", default="", help="연락처")
@click.option("--role", type=click.Choice(["member", "manager"]), default="member", show_default=True)
@click.password_option(prompt="비밀번호", confirmation_prompt="비밀번호 확인")
def create_user(username, name, contact, role, password):
    """사용자를 만든다."""
    if len(password) < auth.MIN_PASSWORD_LENGTH:
        raise click.ClickException(f"비밀번호는 {auth.MIN_PASSWORD_LENGTH}자 이상이어야 합니다.")
    username, name = username.strip(), name.strip()
    if not 1 <= len(username) <= 50 or not name:
        raise click.ClickException("아이디는 1~50자, 이름은 한 글자 이상이어야 합니다.")
    db = connect(_ready_database())
    try:
        auth.create_user(db, username, name, contact.strip(), role, password)
    except sqlite3.IntegrityError:
        raise click.ClickException(f"이미 있는 아이디입니다: {username}") from None
    finally:
        db.close()
    click.echo(f"사용자를 만들었습니다: {username} ({role})")


@main.command("import-items")
@click.argument("file", type=click.Path(exists=True, dir_okay=False, path_type=Path))
def import_items(file):
    """장비 CSV를 가져온다."""
    db = connect(_ready_database())
    try:
        created, updated = csvio.import_items(db, file.read_bytes())
    except ServiceError as error:
        raise click.ClickException(error.message) from None
    finally:
        db.close()
    click.echo(f"새로 만든 장비 {created}건, 고친 장비 {updated}건")


@main.command("run-jobs")
def run_jobs():
    """정기 작업을 지금 한 번 돌린다."""
    click.echo(f"기한 지남 알림 {jobs.run_once(_ready_database())}건")


@main.command()
def serve():
    """웹 서버와 정기 작업을 시작한다."""
    logging.basicConfig(level=logging.INFO, format="%(asctime)s %(levelname)s %(name)s: %(message)s")
    database = _ready_database()
    app = create_app()
    runner = jobs.JobRunner(database, app.config["JOB_INTERVAL_SECONDS"])
    try:
        server = waitress.create_server(
            app, host=app.config["HOST"], port=app.config["PORT"], threads=app.config["THREADS"]
        )
    except OSError as error:
        raise click.ClickException(f"포트 {app.config['PORT']}을 열 수 없습니다: {error}") from None
    signal.signal(signal.SIGTERM, lambda *_: sys.exit(0))
    runner.start()
    click.echo(f"http://{app.config['HOST']}:{app.config['PORT']} 에서 기다립니다. 멈추려면 Ctrl+C를 누르세요.")
    try:
        server.run()
    finally:
        runner.stop()
