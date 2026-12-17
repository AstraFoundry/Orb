"""Generic AT-SPI and XTest bridge for an isolated Xvfb desktop."""

import json
import multiprocessing
import os
import re
import subprocess
import sys
import time
from concurrent.futures import ThreadPoolExecutor
from contextlib import ExitStack

from desktop_geometry import layout_only, pane_shift, position, ring, unallocated_pane

if os.environ.get("ORB_TEST_DISPLAY") != os.environ.get("DISPLAY") or not re.fullmatch(
    r":\d+", os.getenv("DISPLAY", "")
):
    raise RuntimeError("select an isolated test display")


def run(*args):
    return subprocess.check_output(list(map(str, args)), text=True).strip()


def active():
    return int(run("xdotool", "getactivewindow"))


def read(selection=None):
    import pyatspi as a
    from gi.repository import GLib

    wid = active()
    title = run("xdotool", "getwindowname", wid)
    pid = int(run("xdotool", "getwindowpid", wid))
    desktop = a.Registry.getDesktop(0)
    windows = [
        (app, w)
        for app in desktop
        if app.get_process_id() == pid
        for w in app
        if w.getState().contains(a.STATE_ACTIVE) or title and title == w.name
    ]
    if not windows:
        raise ValueError("no active window")
    app, w = windows[-1]
    bounds = tuple(w.queryComponent().getExtents(0))
    geom = run("xwininfo", "-id", wid)
    origin = [int(v) for v in re.findall(r"Absolute upper-left [XY]:\s*(-?\d+)", geom)]
    # A window-id capture uses the client, excluding the title bar and
    # borders. Keep the AT-SPI frame for walking relative coordinates.
    size = [
        int(v) for v in re.findall(r"^\s*(?:Width|Height):\s*(\d+)", geom, re.MULTILINE)
    ]
    if len(origin) != 2 or len(size) != 2 or min(size) <= 0:
        raise ValueError("unknown client area")
    nodes = []
    sensitive = False
    popup = False
    ranges = []
    toggles = []

    def children(node):
        # Snapshot siblings before descending. Index changes during a
        # long recursive walk can skip the remainder of the document.
        for _ in range(2):
            count = min(node.childCount, 100)
            kids = []
            for i in range(count):
                try:
                    kids.append(node.getChildAtIndex(i))
                except (GLib.Error, RuntimeError, LookupError):
                    kids.append(None)
            if all(k is not None for k in kids) and count == min(node.childCount, 100):
                return kids
        # Never request a picture from an incomplete tree that could
        # have hidden a protected field.
        nonlocal sensitive
        sensitive = True
        return [k for k in kids if k is not None]

    def selection_style(field, left, right):
        # One AT-SPI formatting run must cover the whole selection.
        # Leave the selection usable when an app lacks attribute support.
        try:
            attrs, start, end = field.getAttributeRun(left, True)
        except (GLib.Error, RuntimeError, LookupError, NotImplementedError, TypeError):
            return ""
        if not start <= left < right <= end:
            return ""
        allowed = ("weight", "style", "underline", "fg-color")
        parts = []
        for entry in attrs:
            name, _, value = entry.partition(":")
            if name in allowed and re.fullmatch(r"[a-z0-9,.-]{1,24}", value):
                parts.append(entry)
        return " ".join(sorted(parts))

    # Resolve native label relationships only against short captions
    # seen in this very window walk. Do not query external target text.
    captions = {}
    fields = []

    def visible_document(node, value):
        # Multiline range extents can describe just the first and last
        # columns. Check every character against the same local viewport.
        if (
            len(value) > 1024
            or "\n" not in value
            or len(value.encode("utf-16-le")) > 2048
        ):
            return False
        try:
            field = node.queryText()
            if field.characterCount != len(value):
                return False
            ex, ey, ew, eh = node.queryComponent().getExtents(1)
            for i, c in enumerate(value):
                # A space consumed by soft wrap has no glyph rectangle.
                if c in " \n":
                    continue
                x, y, w, h = field.getCharacterExtents(i, 1)
                if not (
                    max(ex, 0) <= x < x + w <= min(ex + ew, bounds[2])
                    and max(ey, 0) <= y < y + h <= min(ey + eh, bounds[3])
                ):
                    return False
            return field.getText(0, -1) == value
        except (GLib.Error, RuntimeError, LookupError, NotImplementedError, TypeError):
            return False

    def labelled_by(node):
        try:
            links = [
                r
                for r in node.getRelationSet()
                if r.getRelationType() == a.RELATION_LABELLED_BY
            ]
            if len(links) == 1 and links[0].getNTargets() == 1:
                return links[0].getTarget(0)
        except (GLib.Error, RuntimeError, LookupError, NotImplementedError, TypeError):
            # Some toolkits provide no relation interface.
            return None
        return None

    def walk(
        n,
        depth,
        menu=False,
        editing=False,
        require_showing=False,
        group="",
        parent=None,
        shift=None,
    ):
        nonlocal sensitive, popup
        if depth > 40 or len(nodes) > 450:
            return
        try:
            state = n.getState()
            role = n.getRoleName()
            if "password" in role:
                sensitive = sensitive or state.contains(a.STATE_SHOWING)
                return
            if (
                depth
                and not state.contains(a.STATE_SHOWING)
                and (
                    not state.contains(a.STATE_VISIBLE)
                    or role
                    in (
                        "menu",
                        "menu item",
                        "check menu item",
                        "radio menu item",
                        "separator",
                    )
                )
            ):
                return
            if state.contains(a.STATE_DEFUNCT):
                return
            component = n.queryComponent()
            screen = tuple(component.getExtents(0))
            x, y, width, height = screen
            # A notebook may hide its tab strip while the active page
            # remains on screen. Never synthesize a rectangle for the
            # tab or expose a sibling page through an unallocated node.
            if role == "page tab" and min(width, height) <= 0:
                if all(
                    state.contains(flag)
                    for flag in (a.STATE_SELECTED, a.STATE_VISIBLE, a.STATE_SHOWING)
                ):
                    for child in children(n):
                        walk(child, depth + 1, menu, editing, True, group, shift=shift)
                return
            if (
                width < 1
                or height < 1
                or (x < 0 and y < 0 and unallocated_pane(role, screen, tuple(component.getExtents(1))))
            ) and not state.contains(a.STATE_SHOWING):
                # A layout container may have no allocation even though its
                # children have visible geometry. Skip the container itself.
                if state.contains(a.STATE_VISIBLE) and role in (
                    "panel",
                    "filler",
                    "section",
                    "grouping",
                ):
                    for child in children(n):
                        walk(child, depth + 1, menu, editing, True, group, shift=shift)
                return
            if require_showing and not state.contains(a.STATE_SHOWING):
                return
            if role == "root pane" and parent and parent != screen and not shift:
                shift = pane_shift(
                    bounds, parent, screen, tuple(component.getExtents(1))
                )
            if shift and width > 0 and height > 0:
                rect = position(
                    bounds, origin, screen, tuple(component.getExtents(1)), shift
                )
                if rect is None:
                    # Never issue ambiguous coordinates. A purely structural
                    # branch has no control to mask. Fail closed on any
                    # unknown role, interactive node or interrupted walk.
                    masked = sensitive
                    sensitive = True
                    if not masked and layout_only(n, a):
                        sensitive = False
                    return
                x, y, width, height = rect
            elif (x, y) == (0, 0) and depth:
                x, y, _, _ = n.queryComponent().getExtents(1)
                x += origin[0] + 10
                y += origin[1] + 10
            if x + width <= 0 or y + height <= 0:
                return
            label = n.name or ""
            caption = None
            if depth and role in ("frame", "tool bar", "panel") and label.strip():
                group = label.strip()[:24]
            visual_only = False
            if not label.strip() and role == "button":
                if not state.contains(a.STATE_ENABLED) or not state.contains(
                    a.STATE_SHOWING
                ):
                    return
                label = (n.description or "").strip()
                if not label:
                    bx, by, bw, bh = bounds
                    if not (
                        bx <= x
                        and by <= y
                        and x + width <= bx + bw
                        and y + height <= by + bh
                    ):
                        return
                    visual_only = True
                    label = f"Icon at {100 * (x + width / 2 - bx) / bw:.1f}%, {100 * (y + height / 2 - by) / bh:.1f}%"
            if not label.strip() and role == "combo box":
                # An unnamed, noneditable selector can still show its
                # current value in the shared image. Do not enumerate
                # hidden options or promote an editable combo to a field.
                bx, by, bw, bh = bounds
                if (
                    state.contains(a.STATE_SHOWING)
                    and state.contains(a.STATE_ENABLED)
                    and state.contains(a.STATE_FOCUSABLE)
                    and not state.contains(a.STATE_EDITABLE)
                    and n.childCount == 0
                    and "Action" in n.get_interfaces()
                    and bx <= x < x + width <= bx + bw
                    and by <= y < y + height <= by + bh
                ):
                    role = "AXPopUpButton"
                    visual_only = True
                    label = f"Dropdown at {100 * (x + width / 2 - bx) / bw:.1f}%, {100 * (y + height / 2 - by) / bh:.1f}%"
            if visual_only and group and role == "button":
                label = group + " · " + label
            if not label and role in (
                "calendar",
                "scroll pane",
                "scroll bar",
                "slider",
                "canvas",
                "drawing area",
                "spin button",
            ):
                label = role
            focused = state.contains(a.STATE_FOCUSED) and role != "page tab"
            value = ""
            scroll_y = ""
            if (
                role in ("slider", "scroll bar", "spin button")
                and "Value" in n.get_interfaces()
            ):
                control = n.queryValue()
                value = str(control.currentValue)
                if (
                    role == "spin button"
                    and n.childCount == 0
                    and state.contains(a.STATE_EDITABLE)
                    and state.contains(a.STATE_ENABLED)
                ):
                    # A leaf spin editor can own keyboard focus independently
                    # of its adjacent slider. Do not promote a parent wrapper.
                    role = "AXSpinButton"
                elif control.maximumValue > control.minimumValue:
                    value += f" [{control.minimumValue:g}, {control.maximumValue:g}]"
                    if role == "scroll bar" and state.contains(a.STATE_VERTICAL):
                        # GtkAdjustment.upper may include the page size.
                        # AT-SPI does not expose that size. A percentage of
                        # maximumValue can therefore understate progress.
                        scroll_y = f"offset {control.currentValue:g}, upper {control.maximumValue:g}, bar height {height}px"
            edit = state.contains(a.STATE_EDITABLE)
            editable_range = False
            selected_text = ""
            style = ""
            insert_only = False
            if role == "document web":
                # A caret in rich text belongs to one paragraph. Selecting
                # all could replace the enclosing document, including quotes.
                editing = (
                    edit
                    and focused
                    and "Text" in n.get_interfaces()
                    and n.queryText().getNSelections() == 0
                )
                if edit:
                    focused = False
            if (
                not label
                and role in ("paragraph", "section", "static", "text")
                and not edit
                and "Text" in n.get_interfaces()
            ):
                label = n.queryText().getText(0, 76).replace("\ufffc", "").strip()
            # Editable document containers may expose only children. Querying
            # a missing Text interface would drop the focused paragraph.
            if (
                edit
                and role in ("entry", "text", "paragraph", "document text")
                and "Text" in n.get_interfaces()
            ):
                value = n.queryText().getText(0, -1)
                role = "AXTextField" if role == "entry" else "AXTextArea"
                if n.getRoleName() == "paragraph":
                    text = n.queryText()
                    focused = focused or (
                        editing and text.caretOffset >= 0 and not text.getNSelections()
                    )
                    value = value.removesuffix("\n")
                    insert_only = True
                    if value and not focused:
                        role = "paragraph"
                    label = label or "Paragraph"
                if not label and role in ("AXTextField", "AXTextArea"):
                    caption = labelled_by(n)
                label = label or role
                if (
                    role == "AXTextArea"
                    and focused
                    and state.contains(a.STATE_FOCUSED)
                    and value
                    and (
                        state.contains(a.STATE_SENSITIVE)
                        or state.contains(a.STATE_ENABLED)
                    )
                    and "EditableText" in n.get_interfaces()
                    and (
                        len(value) <= 120
                        or not insert_only
                        and state.contains(a.STATE_SHOWING)
                        and visible_document(n, value)
                    )
                ):
                    editable_range = True
                    ranges.append((n, [x, y, width, height]))
                    field = n.queryText()
                    if field.getNSelections() == 1:
                        left, right = field.getSelection(0)
                        if 0 <= left < right <= len(value):
                            selected_text = value[left:right]
                            style = selection_style(field, left, right)
            # A blinking caret may add a whitespace-only static node.
            # Do not assign a target ID to that transient layout artifact.
            if (
                role in ("static", "section")
                and not focused
                and not edit
                and not state.contains(a.STATE_SELECTED)
                and not label.replace("\u200b", "").strip()
            ):
                label = ""
            if role in ("check box", "radio button"):
                value = "on" if state.contains(a.STATE_CHECKED) else "off"
                if state.contains(a.STATE_INDETERMINATE):
                    value = "mixed"
            elif role == "toggle button" and state.contains(a.STATE_CHECKABLE):
                value = "on" if state.contains(a.STATE_CHECKED) else "off"
                if state.contains(a.STATE_INDETERMINATE):
                    value = "mixed"
                if (
                    state.contains(a.STATE_ENABLED)
                    and state.contains(a.STATE_SHOWING)
                    and "Action" in n.get_interfaces()
                ):
                    toggles.append((n, [x, y, width, height], label[:76], value))
            elif state.contains(a.STATE_CHECKED):
                label += " (checked)"
            menu = menu or role in ("menu", "popup menu")
            if (
                label
                # GTK may expose every row below a scrolled viewport.
                # Never offer a physical center outside the active window.
                # A popup menu can extend beyond the parent frame.
                and (
                    menu
                    or (
                        bounds[0] <= x + width // 2 < bounds[0] + bounds[2]
                        and bounds[1] <= y + height // 2 < bounds[1] + bounds[3]
                    )
                )
                and role
                not in (
                    "frame",
                    "tool bar",
                    "menu bar",
                    "filler",
                    "root pane",
                    "separator",
                    "status bar",
                    "window",
                )
                and width > 3
                and height > 3
            ):
                rank = (
                    0
                    if focused
                    or (edit and bool(value))
                    or menu
                    and depth > 5
                    or role
                    in (
                        "embedded",
                        "radio button",
                        "check box",
                        "list item",
                        "table cell",
                        "page tab",
                        "dialog",
                    )
                    else (
                        1
                        if focused
                        or role in ("menu", "button", "AXTextField", "AXTextArea")
                        else 2
                    )
                )
                nodes.append(
                    (
                        rank,
                        {
                            "role": role,
                            "label": label[:76],
                            "focused": focused,
                            "visual_only": visual_only,
                            "range_editable": editable_range,
                            "selected_text": selected_text,
                            "selection_style": style,
                            "scroll_y": scroll_y,
                            "insert_only": insert_only,
                            "selected": state.contains(a.STATE_SELECTED),
                            "value": value
                            if editable_range or len(value) <= 120
                            else "",
                            "truncated": not editable_range and len(value) > 120,
                            "X": x,
                            "Y": y,
                            "W": width,
                            "H": height,
                        },
                    )
                )
                if (
                    role in ("label", "static")
                    and state.contains(a.STATE_SHOWING)
                    and len(label) <= 72
                    and label.strip()
                ):
                    captions[n] = label
                if caption is not None:
                    fields.append((nodes[-1][1], caption))
            # A context menu can occupy the whole active popup window
            # without being marked expanded. Only accept its showing rows.
            # Nested menus still need their own evidence of expansion.
            if (
                role == "menu"
                and depth == 1
                and state.contains(a.STATE_SHOWING)
                and (x, y, width, height) == bounds
                and w.getRole() == a.ROLE_WINDOW
                and w.childCount == 1
                and w.getState().contains(a.STATE_ACTIVE)
            ):
                popup = True
                for child in children(n):
                    walk(child, depth + 1, True, editing, True, group)
                return
            if role == "menu" and not any(
                state.contains(k)
                for k in (
                    a.STATE_SELECTED,
                    a.STATE_EXPANDED,
                    a.STATE_ARMED,
                    a.STATE_ACTIVE,
                    a.STATE_FOCUSED,
                )
            ):
                return
            for child in children(n):
                walk(
                    child,
                    depth + 1,
                    menu,
                    editing,
                    require_showing,
                    group,
                    (x, y, width, height),
                    shift,
                )
        except (
            GLib.Error,
            RuntimeError,
            LookupError,
            AttributeError,
            TypeError,
            ValueError,
        ):
            # Nodes can disappear between any two calls across the bus.
            return

    walk(w, 0)
    for item, caption in fields:
        if caption in captions:
            item["label"] = captions[caption]
    if active() != wid:
        raise ValueError("focus moved")
    if selection is not None and selection["op"] == "toggle":
        # A toolbar may report an offset from a stale layout. Press
        # the checked accessible control directly, without guessed pixels.
        found = [
            n
            for n, rect, label, state in toggles
            if rect == selection["rect"]
            and label == selection["label"]
            and state == selection["state"]
        ]
        if wid != selection["id"] or sensitive or len(found) != 1:
            raise ValueError("ambiguous toggle")
        if selection.get("selected"):
            if len(ranges) != 1:
                raise ValueError("missing selection")
            field = ranges[0][0].queryText()
            if (
                field.getNSelections() != 1
                or field.getText(*field.getSelection(0)) != selection["selected"]
            ):
                raise ValueError("changed selection")
        # On a split control the primary action is press. The secondary
        # push action opens a menu and must never be sent as a retry.
        action = found[0].queryAction()
        if [action.getName(i) for i in range(action.nActions)] not in (
            ["press"],
            ["click"],
            ["toggle"],
            ["press", "push"],
        ) or active() != wid:
            raise ValueError("unsupported toggle")
        return bool(action.doAction(0))
    if selection is not None:
        if wid != selection["id"] or len(ranges) != 1 or sensitive:
            raise ValueError("ambiguous document selection")
        node, rect = ranges[0]
        field = node.queryText()
        value, old = selection["before"], selection["old"]
        start = value.index(old)
        end = start + len(old)
        if (
            not old
            or start != value.rindex(old)
            or rect != selection["rect"]
            or field.getText(0, -1) != value
            or not node.getState().contains(a.STATE_FOCUSED)
        ):
            raise ValueError("editor changed")

        # Some toolkits expose the selection for reading only. Use normal
        # cursor keys and verify the exact Unicode offsets before typing.
        def move(key, count):
            if not count:
                return
            if active() != wid or not node.getState().contains(a.STATE_FOCUSED):
                raise ValueError("focus changed")
            run("xdotool", "key", "--delay", 4, "--repeat", count, key)

        def wait_for(offset):
            deadline = time.monotonic() + 0.18
            while field.caretOffset != offset:
                if time.monotonic() > deadline:
                    raise ValueError("unexpected cursor offset")
                time.sleep(0.01)

        def down(count, previous):
            move("Down", count)
            # Gtk may expose an intermediate offset before processing
            # the last key. Do not derive a horizontal count from it.
            deadline = time.monotonic() + 0.18
            while time.monotonic() < deadline:
                pos = field.caretOffset
                time.sleep(0.03)
                if previous < pos == field.caretOffset:
                    return pos
            raise ValueError("vertical movement did not settle")

        move("Home" if node.getRoleName() == "paragraph" else "ctrl+Home", 1)
        wait_for(0)
        # Keep key travel bounded in longer documents. A folded or
        # wrapped line must never move the selection to another offset.
        offset = 0
        if start > 120:
            # Down counts visual lines. Wrapped rows can leave the
            # caret much earlier than predicted by the newline count.
            offset = down(value.count("\n", 0, start), 0)
            for _ in range(32):
                if start - offset <= 120:
                    break
                offset = down(1, offset)
            if not 0 <= start - offset <= 120:
                raise ValueError("unexpected line offset")
        move("Right", start - offset)
        wait_for(start)
        move("shift+Right", end - start)
        wait_for(end)
        if (
            field.getNSelections() != 1
            or tuple(field.getSelection(0)) != (start, end)
            or field.getText(0, -1) != value
            or not node.getState().contains(a.STATE_FOCUSED)
            or active() != wid
        ):
            raise ValueError("selection did not match")
        return True
    items = []
    seen = set()
    for _, n in sorted(nodes, key=lambda x: x[0]):
        k = (n["label"], n["X"], n["Y"])
        if k not in seen and len(items) < 192:
            seen.add(k)
            items.append(dict(n, id=len(items) + 1))
    # Label an anonymous numeric editor only when a single nearby static
    # label shares its row. Use the same identity for approval and readback.
    for item in items:
        if item["role"] == "AXSpinButton" and item["label"] == "spin button":
            names = [
                n["label"]
                for n in items
                if n["role"] in ("static", "label")
                and 0 <= item["X"] - n["X"] - n["W"] <= 80
                and abs(2 * item["Y"] + item["H"] - 2 * n["Y"] - n["H"]) <= 6
            ]
            if len(names) == 1:
                item["label"] = names[0]
    return {
        "ID": wid,
        "Dialog": popup
        or w.getRole() in (a.ROLE_DIALOG, a.ROLE_ALERT)
        or w.getState().contains(a.STATE_MODAL),
        "App": app.name,
        "Name": title,
        "Items": items,
        "NoPreview": sensitive,
        "X": origin[0],
        "Y": origin[1],
        "W": size[0],
        "H": size[1],
    }


if __name__ == "__main__" and len(sys.argv) > 1:
    print(json.dumps(read(json.load(sys.stdin) if sys.argv[1] == "select" else None)))
    sys.exit()


def fresh_view():
    # Exceptions raised by GLib may not survive interprocess transport.
    # A failed walk must not leave the daemon waiting for a response.
    from gi.repository import GLib

    try:
        return read()
    except GLib.Error as exc:
        raise ValueError("incomplete accessibility view") from exc


panels = []
mark_surface = None
pulse = None


def surface():
    # One local X11 query includes the client ID, geometry and title.
    # Its coordinate convention can differ from AT-SPI. Compare like with like.
    return run(
        "xdotool", "getactivewindow", "getwindowgeometry", "--shell", "getwindowname"
    )


def check_marks():
    if not panels:
        return
    try:
        if surface() == mark_surface:
            return
    except (OSError, subprocess.SubprocessError):
        pass
    erase()


def watch_marks():
    global pulse
    pulse = None
    check_marks()
    if panels:
        pulse = root.after(100, watch_marks)


def erase():
    global mark_surface, pulse
    mark_surface = None
    if pulse is not None:
        root.after_cancel(pulse)
        pulse = None
    for panel in panels:
        panel.destroy()
    panels.clear()
    # Flush pending X11 destroys even while a background read is pending.
    root.update_idletasks()


def mark(q):
    global mark_surface
    x, y, w, h = q["rect"]
    op = q["op"]
    if op == "clear" or q.get("reset"):
        erase()
    if op == "clear":
        return

    owner = surface()
    if not owner.startswith(f"WINDOW={q['id']}\n"):
        erase()
        raise ValueError("annotation window changed")
    if panels and mark_surface != owner:
        erase()
    mark_surface = owner

    def box(x, y, w, h, bg, text=""):
        p = tk.Toplevel(root)
        p.overrideredirect(True)
        p.attributes("-topmost", True)
        p.geometry(f"+{max(0, x)}+{max(0, y)}")
        if text:
            tk.Label(
                p,
                text=text,
                fg=q["color"] or "white",
                bg=bg,
                padx=8,
                pady=5,
                wraplength=260,
            ).pack()
        else:
            p.geometry(f"{w}x{h}+{max(0, x)}+{max(0, y)}")
            p.configure(bg=bg)
        p.bind("<Button-1>", lambda _: erase())
        if text:
            p.update_idletasks()
            x = max(0, min(x, root.winfo_screenwidth() - p.winfo_reqwidth()))
            if y + p.winfo_reqheight() > root.winfo_screenheight():
                y = max(0, q["rect"][1] - p.winfo_reqheight() - 6)
            p.geometry(f"+{x}+{y}")
        panels.append(p)

    ink = q["color"] or "#3188ff"
    if op == "note":
        side = x + w + 12 if x + w + 292 < root.winfo_screenwidth() else x
        box(side, y + h + 4, 1, 1, q["background"] or "#24242b", q["text"])
    elif op == "arrow":
        # Draw a real arrow even if the desktop font lacks arrow glyphs.
        left = x + w + 56 <= root.winfo_screenwidth()
        px = x + w + 4 if left else max(0, x - 52)
        py = max(0, y + h // 2 - 11)
        panel = tk.Toplevel(root)
        panel.overrideredirect(True)
        panel.attributes("-topmost", True)
        panel.geometry(f"48x22+{px}+{py}")
        canvas = tk.Canvas(
            panel,
            highlightthickness=0,
            bg="#24242b" if ink in ("white", "yellow") else "white",
        )
        canvas.pack(fill="both", expand=True)
        start, end = (44, 4) if left else (4, 44)
        canvas.create_line(
            start, 11, end, 11, fill=ink, width=3, arrow=tk.LAST, arrowshape=(10, 12, 6)
        )
        panel.bind("<Button-1>", lambda _: erase())
        panels.append(panel)
    elif op == "circle":
        for segment in ring(x, y, w, h):
            box(*segment, ink)
    else:
        for yy in (y - 3, y + h):
            box(x, yy, w, 3, ink)
        for xx in (x - 3, x + w):
            box(xx, y, 3, h, ink)
    root.update()
    if pulse is None:
        watch_marks()
    if not panels:
        raise ValueError("lost the annotation window")


last_window = None


def read_view():
    if readers is None:
        return json.loads(run("/usr/bin/python3", __file__, "read"))
    return readers.apply_async(fresh_view).get(timeout=3)


def read_with_marks():
    if not panels:
        return read_view()
    # A slow accessibility walk blocks Tk's usual timer. Keep all Tk
    # operations on the foreground thread while the reader works.
    with ThreadPoolExecutor(max_workers=1) as executor:
        pending = executor.submit(read_view)
        while panels and not pending.done():
            try:
                return pending.result(timeout=0.08)
            except TimeoutError:
                check_marks()
        return pending.result()


def request(q):
    global last_window
    op = q["op"]
    if op == "read":
        view = read_with_marks()
        if last_window != view["ID"]:
            erase()
        last_window = view["ID"]
        return {"window": view}
    if active() != q["id"]:
        raise ValueError("window changed")
    if op in ("select_span", "toggle"):
        receipt = subprocess.run(
            ["/usr/bin/python3", __file__, "select"],
            input=json.dumps(q),
            capture_output=True,
            text=True,
            timeout=3,
            check=True,
        )
        if json.loads(receipt.stdout) is not True or active() != q["id"]:
            raise ValueError("accessibility action not confirmed")
        return {}
    if op in ("highlight", "circle", "arrow", "note", "clear"):
        mark(q)
        return {}
    erase()
    x, y, w, h = q["rect"]
    if op in ("click", "right_click", "double_click"):
        run(
            "xdotool",
            "mousemove",
            x + w // 2,
            y + h // 2,
            "click",
            "--repeat",
            2 if op == "double_click" else 1,
            3 if op == "right_click" else 1,
        )
        # The host already waits for the new controls after the button
        # release. Keep that wait cancellable in Session.readback.
        return {}
    elif op == "drag":
        try:
            run(
                "xdotool",
                "mousemove",
                x + w // 2,
                y + h // 2,
                "mousedown",
                1,
                "sleep",
                0.1,
                "mousemove",
                *q["to"],
                "sleep",
                0.25,
            )
        finally:
            run("xdotool", "mouseup", 1)
    elif op in ("scroll_up", "scroll_down"):
        run(
            "xdotool",
            "mousemove",
            x + w // 2,
            y + h // 2,
            "click",
            "--repeat",
            # XTest sends discrete wheel ticks. Applications set their own scale.
            max(1, min(16, abs(q["dy"]) // 120)),
            4 if op == "scroll_up" else 5,
        )
    elif op == "key":
        run(
            "xdotool",
            "key",
            {
                "escape": "Escape",
                "next_app": "alt+Tab",
                "space": "space",
                "left": "Left",
                "right": "Right",
                "up": "Up",
                "down": "Down",
                "return": "Return",
                "tab": "Tab",
                "shift_tab": "shift+Tab",
                "find": "ctrl+f",
                "new": "ctrl+n",
                "new_tab": "ctrl+t",
                "undo": "ctrl+z",
                "open": "ctrl+o",
                "save": "ctrl+s",
                "zoom_in": "ctrl+plus",
                "zoom_out": "ctrl+minus",
                "home": "Home",
                "end": "End",
                "document_start": "ctrl+Home",
                "document_end": "ctrl+End",
                "page_up": "Prior",
                "page_down": "Next",
                "control_left": "ctrl+Left",
                "control_right": "ctrl+Right",
            }[q["key"]],
        )
        # Navigation uses the host's cancellable settling timer. Slow
        # redraws still take the longer path after an unstable preview.
        if q.get("navigation"):
            return {}
    elif op in ("type", "replace"):
        if op == "replace":
            run("xdotool", "key", "ctrl+a")
        # XTest can lose characters while the toolkit updates its keymap
        # for Unicode input. Pace those writes, then let the normal host
        # readback decide whether the whole field matches. Never replay.
        pacing = () if q["text"].isascii() else ("--delay", 60)
        run("xdotool", "type", *pacing, "--", q["text"])
    else:
        raise ValueError("unsupported")
    time.sleep(0.3)
    return {}


def receive(*_):
    line = sys.stdin.readline()
    if not line:
        root.quit()
        return
    try:
        r = request(json.loads(line))
    except (
        tk.TclError,
        multiprocessing.TimeoutError,
        multiprocessing.ProcessError,
        RuntimeError,
        ImportError,
        AttributeError,
        OSError,
        subprocess.SubprocessError,
        ValueError,
        LookupError,
        TypeError,
    ) as e:
        if panels:
            erase()
        r = {"error": type(e).__name__}
    print(json.dumps(r), flush=True)


if __name__ == "__main__":
    import tkinter as tk

    root = tk.Tk()
    root.withdraw()
    # Share imports only. Each read gets a fresh process and AT-SPI
    # connection, with no cached focus or nodes from the last window.
    with ExitStack() as resources:
        readers = None
        # A separate Python may own Tk while only system Python has GI.
        if (
            os.path.samefile(sys.executable, "/usr/bin/python3")
            and sys.prefix == sys.base_prefix
        ):
            ctx = multiprocessing.get_context("forkserver")
            ctx.set_forkserver_preload(["pyatspi"])
            readers = resources.enter_context(ctx.Pool(1, maxtasksperchild=1))
        root.createfilehandler(sys.stdin, tk.READABLE, receive)
        root.mainloop()
