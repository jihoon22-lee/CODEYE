"""날짜 계산. 모든 날짜는 서버의 현지 시각을 기준으로 한다."""

import re
from datetime import date, datetime, timedelta

from .errors import ValidationError


def today():
    return date.today()


def now_text():
    return datetime.now().isoformat(sep=" ", timespec="seconds")


def parse_date(value, label):
    if isinstance(value, str):
        try:
            return date.fromisoformat(value.strip())
        except ValueError:
            pass
    raise ValidationError(f"{label} 날짜를 YYYY-MM-DD 형식으로 입력하세요.")


def each_day(start, end):
    return [shift_day(start, offset) for offset in range((end - start).days + 1)]


def shift_day(day, days):
    return day + timedelta(days=days)


def shift_month(first, months):
    index = first.year * 12 + first.month - 1 + months
    return date(index // 12, index % 12 + 1, 1)


def month_range(month):
    """'YYYY-MM'이 가리키는 달의 1일과 그다음 달의 1일을 돌려준다. 비어 있으면 이번 달이다."""
    if not month:
        first = today().replace(day=1)
    else:
        matched = re.fullmatch(r"(20[0-9]{2})-(0[1-9]|1[0-2])", month)
        if matched is None:
            raise ValidationError("월을 YYYY-MM 형식으로 입력하세요.")
        first = date(int(matched[1]), int(matched[2]), 1)
    return first, shift_month(first, 1)
