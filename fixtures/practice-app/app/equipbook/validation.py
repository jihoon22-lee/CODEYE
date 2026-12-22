"""입력값 확인."""

from .errors import ValidationError


def clean_text(value, label, limit, required=False):
    if value is None:
        value = ""
    if not isinstance(value, str):
        raise ValidationError(f"{label} 값은 글자여야 합니다.")
    value = value.strip()
    if required and not value:
        raise ValidationError(f"{label} 값을 입력하세요.")
    if len(value) > limit:
        raise ValidationError(f"{label} 값은 {limit}자를 넘을 수 없습니다.")
    return value


def positive_int(value, label, limit=1000):
    """JSON 정수와 숫자 글자를 받는다. true/false와 소수는 받지 않는다."""
    if isinstance(value, str) and value.strip().isascii() and value.strip().isdigit() and len(value.strip()) < 10:
        value = int(value)
    if isinstance(value, bool) or not isinstance(value, int) or not 1 <= value <= limit:
        raise ValidationError(f"{label} 값은 1 이상 {limit} 이하의 정수여야 합니다.")
    return value
