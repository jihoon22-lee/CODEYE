"""Type comments mypy cannot read: it stops at this file."""


def total(a: int, b: int) -> int:
    # type: (int) -> int
    return a + b


def scale(
    value,  # type: *int
    factor=2,
):
    return value * factor
