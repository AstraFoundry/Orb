"""Reconcile AT-SPI screen and window coordinates for a full-size pane."""


def absolute(frame, relative):
    return (frame[0] + relative[0], frame[1] + relative[1], *relative[2:])


def pane_shift(frame, parent, screen, relative):
    # An embedded accessibility tree may cache its screen origin until
    # pointer motion. Only a filling pane gives an independent anchor.
    if not parent or parent == screen or screen[2:] != parent[2:]:
        return None
    if absolute(frame, relative) != parent or min(parent[2:]) <= 0:
        return None
    x, y, w, h = parent
    fx, fy, fw, fh = frame
    if not (fx <= x and fy <= y and x + w <= fx + fw and y + h <= fy + fh):
        return None
    return (x - screen[0], y - screen[1])


def position(frame, client_origin, screen, relative, shift):
    # Never translate a child twice if the toolkit refreshed mid-walk.
    # Descendants supplied by another toolkit may already agree with
    # the X11 client area, which excludes the window decorations.
    if screen == absolute(client_origin, relative):
        return screen
    expected = absolute(frame, relative)
    if screen == expected or absolute(shift, screen) == expected:
        return expected
    return None


def layout_only(root, api):
    """Prove a bounded branch contains only inert layout nodes."""
    pending = [root]
    remaining = 32
    while pending:
        node = pending.pop()
        remaining -= 1
        if node is None or node.getRoleName() not in {"panel", "filler", "grouping"}:
            return False
        if not set(node.get_interfaces()) <= {"Accessible", "Collection", "Component"}:
            return False
        state = node.getState()
        if any(
            state.contains(flag)
            for flag in (
                api.STATE_FOCUSABLE,
                api.STATE_FOCUSED,
                api.STATE_EDITABLE,
                api.STATE_DEFUNCT,
            )
        ):
            return False
        count = node.childCount
        if not 0 <= count <= remaining - len(pending):
            return False
        pending.extend(node.getChildAtIndex(i) for i in range(count))
        if node.childCount != count:
            return False
    return True


def ring(x, y, w, h):
    """Outline a wide caption with rounded ends outside its text bounds."""
    import math

    if w < 2 * h:
        for i in range(72):
            angle = i * math.pi / 36
            yield (
                round(x + w / 2 + (w / 2 + 4) * math.cos(angle)) - 1,
                round(y + h / 2 + (h / 2 + 4) * math.sin(angle)) - 1,
                3,
                3,
            )
        return
    # Keep the corners clear of the first and last letters. A single
    # wide ellipse clips both. Cap the arc size for large panels.
    radius = min(24, (h + 6) // 2)
    for top in (y - 3, y + h + 1):
        yield x, top, w, 2
    for row in range(radius):
        outer = round(math.sqrt(radius**2 - (radius - row - 0.5) ** 2))
        inner = round(math.sqrt(max(0, (radius - 2) ** 2 - (radius - row - 0.5) ** 2)))
        for top in (y - 3 + row, y + h + 2 - row):
            for left in (x - outer, x + w + inner):
                yield left, top, max(1, outer - inner), 1
    middle = h + 6 - radius * 2
    if middle:
        for left in (x - radius, x + w + radius - 2):
            yield left, y - 3 + radius, 2, middle


def unallocated_pane(role, screen, relative):
    """Some hidden layout nodes use G_MININT for both coordinate systems.

    Treat them like zero-size containers. The caller still descends into
    children and checks protected controls. Never translate the sentinel.
    """
    missing = (-(1 << 31),) * 2
    return (
        role in ("panel", "filler", "section", "grouping")
        and screen[:2] == relative[:2] == missing
    )
