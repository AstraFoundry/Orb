"""Read the saved brownie recipe independently of how it was dictated."""

import re
from decimal import Decimal


def ingredients(text):
    lines = [" ".join(s.casefold().split()) for s in text.splitlines() if s.strip()]
    if not lines or lines[0] != "brownies":
        return None
    amounts = {}
    eggs = 0
    for line in lines[1:]:
        if line in {"two eggs", "2 eggs"}:
            eggs += 1
            continue
        match = re.fullmatch(r"(\w+) (\d+(?:\.\d+)?) *(?:g|grams?|克)", line)
        if not match or match[1] in amounts:
            return None
        amounts[match[1]] = Decimal(match[2])
    return amounts if eggs == 1 else None


def saved_amounts(path, expected):
    try:
        return ingredients(path.read_text()) == expected
    except (OSError, UnicodeError):
        return None
