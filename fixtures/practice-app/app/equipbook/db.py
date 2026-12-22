"""SQLite 연결과 트랜잭션."""

import sqlite3
from contextlib import contextmanager
from pathlib import Path

from flask import current_app, g

SCHEMA = Path(__file__).with_name("schema.sql")


def connect(path):
    db = sqlite3.connect(path, timeout=10)
    db.row_factory = sqlite3.Row
    db.execute("PRAGMA foreign_keys = ON")
    db.execute("PRAGMA synchronous = NORMAL")  # WAL 방식에서는 프로세스가 죽어도 확정한 내용이 남는다.
    return db


def init_db(path):
    db = connect(path)
    try:
        db.execute("PRAGMA journal_mode = WAL")
        db.executescript(SCHEMA.read_text(encoding="utf-8"))
    finally:
        db.close()


def is_initialized(path):
    if not Path(path).is_file():
        return False
    db = connect(path)
    try:
        row = db.execute("SELECT 1 FROM sqlite_master WHERE type = 'table' AND name = 'bookings'").fetchone()
        return row is not None
    finally:
        db.close()


@contextmanager
def transaction(db):
    """쓰기 잠금을 먼저 잡고, 끝나면 확정하고, 예외가 나면 되돌린다."""
    db.execute("BEGIN IMMEDIATE")
    try:
        yield db
    except BaseException:
        db.rollback()
        raise
    db.commit()


def get_db():
    if "db" not in g:
        g.db = connect(current_app.config["DATABASE"])
    return g.db


def close_db(_error=None):
    db = g.pop("db", None)
    if db is not None:
        db.close()
