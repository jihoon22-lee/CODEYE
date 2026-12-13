"""A type comment that disagrees with the annotations (mypy still checks the file)."""


def total(a: int, b: int) -> int:
    # type: (int) -> int
    return a + b
