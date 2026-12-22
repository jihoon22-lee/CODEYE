"""환경변수와 .env 파일에서 설정을 읽는다."""

import os
import secrets
from pathlib import Path

from dotenv import load_dotenv


class ConfigError(Exception):
    pass


def _integer(name, default, minimum, maximum):
    raw = os.environ.get(name, "").strip()
    if not raw:
        return default
    try:
        value = int(raw)
    except ValueError:
        raise ConfigError(f"{name} 값은 정수여야 합니다: {raw}") from None
    if not minimum <= value <= maximum:
        raise ConfigError(f"{name} 값은 {minimum}~{maximum} 사이여야 합니다: {raw}")
    return value


def load_settings():
    load_dotenv(Path.cwd() / ".env")
    data_dir = Path(os.environ.get("DATA_DIR", "").strip() or "data").resolve()
    data_dir.mkdir(mode=0o700, parents=True, exist_ok=True)
    return {
        "DATA_DIR": str(data_dir),
        "HOST": os.environ.get("HOST", "").strip() or "127.0.0.1",
        "PORT": _integer("PORT", 8570, 1, 65535),
        "THREADS": _integer("THREADS", 8, 1, 64),
        "SESSION_MINUTES": _integer("SESSION_MINUTES", 30, 1, 1440),
        "MAX_BOOKING_DAYS": _integer("MAX_BOOKING_DAYS", 14, 1, 60),
        "JOB_INTERVAL_SECONDS": _integer("JOB_INTERVAL_SECONDS", 300, 1, 86400),
        "COOKIE_SECURE": _integer("COOKIE_SECURE", 0, 0, 1) == 1,
    }


def database_path(settings):
    return str(Path(settings["DATA_DIR"]) / "equipbook.db")


def secret_key(data_dir):
    """SECRET_KEY가 비어 있으면 한 번 만든 키를 파일에 두고 계속 쓴다."""
    configured = os.environ.get("SECRET_KEY", "").strip()
    if configured:
        return configured
    path = Path(data_dir) / "secret_key"
    if not path.exists():
        descriptor = os.open(path, os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600)
        with os.fdopen(descriptor, "w", encoding="ascii") as handle:
            handle.write(secrets.token_hex(32))
    return path.read_text(encoding="ascii").strip()
