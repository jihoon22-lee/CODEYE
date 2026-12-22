"""장비 설명서 파일."""

import os
from pathlib import Path

from .errors import NotFound, ValidationError

ALLOWED = (".pdf", ".txt")


def save(folder, item, upload):
    """설명서를 장비 코드 이름으로 저장하고 파일 이름을 돌려준다."""
    suffix = Path(upload.filename or "").suffix.lower()
    if suffix not in ALLOWED:
        raise ValidationError("설명서는 PDF나 TXT 파일만 올릴 수 있습니다.")
    filename = item["code"] + suffix
    target = Path(folder) / filename
    partial = target.with_name(filename + ".part")
    upload.save(partial)
    os.replace(partial, target)
    if item["manual_file"] and item["manual_file"] != filename:
        (Path(folder) / item["manual_file"]).unlink(missing_ok=True)
    return filename


def locate(folder, name):
    """설명서 폴더 안의 파일 경로를 돌려준다."""
    path = os.path.join(folder, name)
    if not path.startswith(folder) or not os.path.isfile(path):
        raise NotFound("설명서를 찾을 수 없습니다.")
    return path
