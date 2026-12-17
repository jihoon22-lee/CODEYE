"""Untyped fixture: one error in an annotated function, one in a function without annotations."""


def total(values: list[int]) -> int:
    return sum(values) + "1"


def legacy(values):
    count: int = "many"
    return count
