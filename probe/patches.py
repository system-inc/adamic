"""Patch prerequisites shared by preparation and pair probes."""


def with_ancestors(heads, members):
    """Return the selected heads and their laid-from chains in wave order."""
    selected = set()
    for number in members:
        while number is not None and number not in selected:
            selected.add(number)
            parent = heads[number - 1].get("laid_from_head")
            if parent is not None and (type(parent) is not int or not 1 <= parent < number):
                raise ValueError(f"invalid laid_from_head {parent!r} for head {number}")
            number = parent
    return tuple(sorted(selected))
