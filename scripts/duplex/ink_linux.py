"""X11 overlay for the isolated AT-SPI benchmark. No input dispatch."""

import json
import os
import re
import subprocess
import sys

import cairo
import gi

gi.require_version("Gtk", "3.0")
gi.require_version("Gdk", "3.0")
from gi.repository import Gdk, GLib, Gtk

if os.environ.get("ORB_TEST_DISPLAY") != os.getenv("DISPLAY") or not re.fullmatch(
    r":\d+", os.getenv("DISPLAY", "")
):
    raise RuntimeError("select an isolated test display")


def front():
    return subprocess.check_output(
        ["xdotool", "getactivewindow", "getwindowgeometry", "--shell", "getwindowname"],
        text=True,
    )


class Overlay:
    def __init__(self):
        self.panel = Gtk.Window(type=Gtk.WindowType.POPUP)
        self.panel.set_accept_focus(False)
        self.panel.set_focus_on_map(False)
        self.panel.set_decorated(False)
        self.panel.set_app_paintable(True)
        self.panel.connect("draw", self.draw)
        self.owner = None
        GLib.timeout_add(75, self.watch)

    def clear(self):
        self.panel.hide()
        self.owner = None

    def watch(self):
        if self.owner:
            try:
                if front() != self.owner:
                    self.clear()
            except subprocess.SubprocessError:
                self.clear()
        return True

    def draw(self, widget, ctx):
        ctx.set_source_surface(self.surface)
        ctx.paint()
        return True

    def show(self, update):
        if update.get("clear"):
            self.clear()
            self.panel.get_display().sync()
            return
        owner = front()
        if not owner.startswith("WINDOW=%d\n" % update["id"]):
            raise ValueError("lost window")
        scene = update["scene"]
        strokes = list(scene["Marks"] or [])
        if scene["Preview"]:
            strokes.append(scene["Preview"])
        if not strokes:
            self.clear()
            return
        x, y, w, h = update["rect"]
        if not 0 < w <= 8192 or not 0 < h <= 8192:
            raise ValueError("invalid bounds")
        self.surface = cairo.ImageSurface(cairo.FORMAT_ARGB32, w, h)
        ctx = cairo.Context(self.surface)
        ctx.set_line_cap(cairo.LINE_CAP_ROUND)
        ctx.set_line_join(cairo.LINE_JOIN_ROUND)
        ctx.set_font_size(17)
        for stroke in strokes:
            color = Gdk.RGBA()
            if not color.parse(stroke["Color"]):
                raise ValueError("unknown color")
            Gdk.cairo_set_source_rgba(ctx, color)
            ctx.set_line_width(stroke["Width"])
            pts = [(p["X"] * w / 1000, p["Y"] * h / 1000) for p in stroke["Points"]]
            ctx.move_to(*pts[0])
            if stroke["Tool"] == "text":
                ctx.rel_move_to(0, 17)
                ctx.show_text(stroke["Text"])
            else:
                if len(pts) == 1:
                    ctx.line_to(*pts[0])
                for i, point in enumerate(pts[1:], 1):
                    if stroke["Points"][i].get("Move"):
                        ctx.move_to(*point)
                    else:
                        ctx.line_to(*point)
                ctx.stroke()
        self.panel.move(x, y)
        self.panel.resize(w, h)
        self.panel.realize()
        self.panel.shape_combine_region(Gdk.cairo_region_create_from_surface(self.surface))
        self.panel.input_shape_combine_region(cairo.Region())
        self.panel.show()
        self.panel.queue_draw()
        self.owner = owner
        self.panel.get_display().sync()

    def receive(self, fd, condition):
        line = sys.stdin.readline()
        if not line:
            Gtk.main_quit()
            return False
        try:
            self.show(json.loads(line))
            print("{}", flush=True)
        except (ValueError, KeyError, subprocess.SubprocessError, cairo.Error) as exc:
            self.clear()
            print(json.dumps({"error": str(exc)}), flush=True)
        return True


overlay = Overlay()
GLib.io_add_watch(sys.stdin, GLib.IO_IN | GLib.IO_HUP, overlay.receive)
Gtk.main()
