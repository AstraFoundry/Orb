import unittest

from desktop_geometry import layout_only, ring, unallocated_pane


class Node:
    STATE_FOCUSABLE = 1
    STATE_FOCUSED = 2
    STATE_EDITABLE = 3
    STATE_DEFUNCT = 4

    def __init__(self, *children, role="grouping", flag=None, interface="Component"):
        self.children = children
        self.role = role
        self.flag = flag
        self.interface = interface
        self.childCount = len(children)

    def getChildAtIndex(self, i):
        return self.children[i]

    def getRoleName(self):
        return self.role

    def get_interfaces(self):
        return ["Accessible", self.interface]

    def getState(self):
        return self

    def contains(self, flag):
        return self.flag == flag


class TestLayout(unittest.TestCase):
    def test_unallocated_pane(self):
        missing = (-(1 << 31), -(1 << 31), 1, 1)
        self.assertTrue(unallocated_pane("panel", missing, missing))
        self.assertFalse(unallocated_pane("entry", missing, missing))
        self.assertFalse(unallocated_pane("panel", missing, (0, 0, 1, 1)))
        self.assertFalse(unallocated_pane("filler", (-5, -5, 1, 1), missing))

    def test_layout_does_not_hide_content(self):
        self.assertTrue(
            layout_only(Node(Node(role="panel"), Node(role="filler")), Node)
        )
        for child in (
            None,
            Node(role="password text"),
            Node(role="unknown"),
            Node(flag=Node.STATE_EDITABLE),
            Node(flag=Node.STATE_FOCUSABLE),
            Node(flag=Node.STATE_FOCUSED),
            Node(flag=Node.STATE_DEFUNCT),
            Node(interface="Text"),
            Node(interface="Action"),
            Node(*[Node() for _ in range(32)]),
        ):
            self.assertFalse(layout_only(Node(Node(child)), Node))

    def test_long_caption_ring_keeps_letters_clear(self):
        for width, height in ((66, 10), (200, 18), (1280, 96)):
            segments = list(ring(0, 0, width, height))
            self.assertLess(len(segments), 110)
            self.assertLess(min(x for x, _, _, _ in segments), -3)
            for x, y, w, h in segments:
                self.assertTrue(w > 0 and h > 0)
                self.assertTrue(x + w <= 0 or x >= width or y + h <= 0 or y >= height)
                self.assertTrue(y >= -3 and y + h <= height + 3)
