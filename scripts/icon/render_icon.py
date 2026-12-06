"""Render Orb's app icon: a ceramic yellow orb in front of a lacquered ink
tile, with an orbit ring and one paper moon. Physically motivated shading in
linear light, supersampled, then written as an sRGB PNG with alpha.

    uv run --with numpy --with pillow --with scipy python scripts/icon/render_icon.py out.png
"""
import sys

import numpy as np
from PIL import Image
from scipy.ndimage import gaussian_filter
from scipy.spatial import cKDTree

SS = 2  # supersampling
N = 1024 * SS
OUT = sys.argv[1] if len(sys.argv) > 1 else "icon.png"


def lin(c):
    c = np.asarray(c, dtype=np.float64) / 255.0
    return np.where(c <= 0.04045, c / 12.92, ((c + 0.055) / 1.055) ** 2.4)


def srgb(x):
    x = np.clip(x, 0, 1)
    return np.where(x <= 0.0031308, x * 12.92, 1.055 * x ** (1 / 2.4) - 0.055)


def norm(v):
    return v / np.linalg.norm(v)


def smooth(a, b, x):
    t = np.clip((x - a) / (b - a), 0, 1)
    return t * t * (3 - 2 * t)


ys, xs = np.mgrid[0:N, 0:N].astype(np.float64) + 0.5
s = SS
L = norm(np.array([-0.48, -0.70, 0.78]))  # softbox, top left, toward viewer
V = np.array([0.0, 0.0, 1.0])
H = norm(L + V)

# ---- Tile: a squircle in lacquered warm ink -------------------------------
x0, y0, x1, y1 = 100 * s, 100 * s, 924 * s, 924 * s
cx_t, cy_t = (x0 + x1) / 2, (y0 + y1) / 2
half = (x1 - x0) / 2
u = np.abs(xs - cx_t) / half
v = np.abs(ys - cy_t) / half
n_exp = 5.2
sq = (u ** n_exp + v ** n_exp) ** (1 / n_exp)
edge_w = 1.2 / half
tile_a = 1 - smooth(1 - edge_w, 1 + edge_w, sq)

top = lin([38, 34, 30])
bottom = lin([9, 8, 8])
t = np.clip((ys - y0) / (y1 - y0), 0, 1)[..., None]
tile = top * (1 - t) ** 1.25 + bottom * (1 - (1 - t) ** 1.25)
# a broad sheen across the upper third, as lacquer under a softbox
sheen = np.exp(-(((xs - (cx_t - 120 * s)) / (520 * s)) ** 2 + ((ys - (y0 + 60 * s)) / (260 * s)) ** 2))
tile = tile + lin([70, 62, 52]) * 0.22 * sheen[..., None]
# vignette toward the corners
tile *= (1 - 0.18 * np.clip(sq - 0.55, 0, 1) ** 1.5)[..., None]

# ---- Orb ---------------------------------------------------------------
C = np.array([512.0 * s, 488.0 * s, 0.0])
R = 236.0 * s
dx = (xs - C[0]) / R
dy = (ys - C[1]) / R
r2 = dx * dx + dy * dy
inside = r2 < 1
nz = np.sqrt(np.clip(1 - r2, 0, 1))
nrm = np.stack([dx, dy, nz], -1)
orb_z = nz * R  # height of the surface toward the viewer

# ---- Ring and moon -----------------------------------------------------
tilt = np.radians(74)
spin = np.radians(-18)
Rr = 1.42 * R
tube = 2.6 * s
theta = np.linspace(0, 2 * np.pi, 6000, endpoint=False)
ring = np.stack([Rr * np.cos(theta), Rr * np.sin(theta) * np.cos(tilt), Rr * np.sin(theta) * np.sin(tilt)], -1)
rot = np.array([[np.cos(spin), -np.sin(spin), 0], [np.sin(spin), np.cos(spin), 0], [0, 0, 1]])
ring = ring @ rot.T + C

def on_ring(deg):
    a = np.radians(deg)
    return np.array([Rr * np.cos(a), Rr * np.sin(a) * np.cos(tilt), Rr * np.sin(a) * np.sin(tilt)]) @ rot.T + C


moons = [(on_ring(58), 50.0 * s), (on_ring(212), 30.0 * s)]
mp, Rm = moons[0]
tree = cKDTree(ring[:, :2])
dist, idx = tree.query(np.stack([xs.ravel(), ys.ravel()], -1), workers=-1)
dist = dist.reshape(xs.shape)
idx = idx.reshape(xs.shape)
ring_pt = ring[idx]
in_ring = dist < tube + s
off = np.stack([(xs - ring_pt[..., 0]), (ys - ring_pt[..., 1])], -1) / tube
oz = np.sqrt(np.clip(1 - (off ** 2).sum(-1), 0, 1))
ring_n = np.concatenate([off, oz[..., None]], -1)
ring_z = ring_pt[..., 2] + oz * tube
ring_a = 1 - smooth(tube - 0.9 * s, tube + 0.9 * s, dist)

def moon_geom(mp, Rm):
    mdx = (xs - mp[0]) / Rm
    mdy = (ys - mp[1]) / Rm
    mr2 = mdx * mdx + mdy * mdy
    mnz = np.sqrt(np.clip(1 - mr2, 0, 1))
    n = np.stack([mdx, mdy, mnz], -1)
    z = mp[2] + mnz * Rm
    a = 1 - smooth(1 - 1.0 / Rm * s, 1 + 1.0 / Rm * s, np.sqrt(mr2))
    return n, z, a, mnz


# ---- Shadows on the tile: orb, ring and moon, cast down-right ----------
lift = 150 * s  # how far the orb floats in front of the tile
shift = -L[:2] / L[2] * lift * 0.55
sh = np.zeros_like(xs)
sh = np.maximum(sh, (((xs - C[0] - shift[0]) / (R * 0.98)) ** 2 + ((ys - C[1] - shift[1]) / (R * 0.96)) ** 2 < 1).astype(float))
rs = ring + np.array([shift[0], shift[1], 0]) * 1.15
for p in rs[::6]:
    pass
ring_shadow = np.zeros_like(xs)
rtree = cKDTree(rs[:, :2])
d2, _ = rtree.query(np.stack([xs.ravel(), ys.ravel()], -1), workers=-1)
ring_shadow = (d2.reshape(xs.shape) < tube * 1.3).astype(float)
moon_shadow = np.zeros_like(xs)
for mq, rq in moons:
    moon_shadow = np.maximum(moon_shadow, (((xs - mq[0] - shift[0] * 1.2) ** 2 + (ys - mq[1] - shift[1] * 1.2) ** 2) < (rq * 0.98) ** 2).astype(float))
shadow = gaussian_filter(sh, 34 * s) * 0.62 + gaussian_filter(sh, 10 * s) * 0.18
shadow += gaussian_filter(ring_shadow, 8 * s) * 0.18 + gaussian_filter(moon_shadow, 14 * s) * 0.5
shadow = np.clip(shadow, 0, 0.82)
tile = tile * (1 - shadow[..., None])

# the orb's warm light bouncing on the lacquer around it
bounce = np.exp(-np.clip(np.sqrt(r2) - 1, 0, None) * 2.6) * (~inside)
bounce *= (0.6 + 0.4 * np.clip(dy + 0.6, 0, 1.6) / 1.6)
tile = tile + lin([255, 196, 0]) * 0.035 * bounce[..., None]

# ---- Orb shading ---------------------------------------------------------
yellow = lin([255, 202, 0])
amber = lin([246, 142, 0])
core = lin([104, 38, 0])
ndl = (nrm @ L)
wrap = np.clip((ndl + 0.22) / 1.22, 0, 1)
diffuse = wrap ** 1.35
col = core * (1 - diffuse[..., None]) + yellow * diffuse[..., None]
# subsurface warmth along the terminator
term = np.exp(-((ndl - 0.05) / 0.22) ** 2)
col = col + (amber - col) * (0.55 * term)[..., None]
# sky light from above, dark tile below
amb = 0.10 + 0.10 * np.clip(-dy, 0, 1)
col = col + yellow * amb[..., None] * 0.35
# moon's soft shadow on the orb
P = np.stack([xs, ys, orb_z], -1)
to_m = mp - P
along = to_m @ L
closest = np.linalg.norm(to_m - along[..., None] * L, axis=-1)
moon_occ = (along > 0) * (1 - smooth(Rm * 0.75, Rm * 1.6, closest))
col *= (1 - 0.42 * moon_occ)[..., None]
# cream rim from light bouncing off the room on the right
rim = (1 - nz) ** 2.6 * np.clip(dx * 0.85 + dy * 0.25, 0, 1)
col = col + lin([255, 236, 190]) * (0.55 * rim)[..., None]
# speculars: a broad softbox sheen and a tight hot spot
ndh = np.clip(nrm @ H, 0, 1)
fres = 0.04 + 0.96 * (1 - nz) ** 5
# the softbox seen in the glaze: a rounded window, not a dot
hx, hy = H[0], H[1]
ang = np.radians(-38)
qx = (dx - hx * 0.92) * np.cos(ang) - (dy - hy * 0.92) * np.sin(ang)
qy = (dx - hx * 0.92) * np.sin(ang) + (dy - hy * 0.92) * np.cos(ang)
bw, bh, br = 0.22, 0.1, 0.09
ddx = np.clip(np.abs(qx) - (bw - br), 0, None)
ddy = np.clip(np.abs(qy) - (bh - br), 0, None)
box = np.sqrt(ddx ** 2 + ddy ** 2) - br
window = 1 - smooth(-0.006, 0.010, box)
window *= (0.55 + 0.45 * smooth(bw, -bw, qx)) * nz ** 0.6
spec = 0.16 * ndh ** 12 + 0.78 * window + 0.22 * fres * np.clip(-dy + 0.2, 0, 1)
col = col + lin([255, 251, 242]) * spec[..., None]
# edge darkening for roundness
col *= (0.8 + 0.2 * nz)[..., None]

# ---- Ring and moon shading ---------------------------------------------
paper = lin([238, 232, 222])
paper_sh = lin([120, 108, 94])
rdl = np.clip((ring_n @ L + 0.2) / 1.2, 0, 1)
ring_col = paper_sh * (1 - rdl[..., None]) + paper * rdl[..., None]
ring_col += lin([255, 252, 245]) * (0.6 * np.clip(ring_n @ H, 0, 1) ** 60)[..., None]
# lit warm where it faces the orb
to_c = C - ring_pt
to_c /= np.linalg.norm(to_c, axis=-1, keepdims=True)
ring_col += lin([255, 190, 0]) * (0.22 * np.clip((ring_n * to_c).sum(-1), 0, 1))[..., None]

def moon_color(mp, n, mnz):
    mdl = np.clip((n @ L + 0.2) / 1.2, 0, 1)
    c = paper_sh * (1 - mdl[..., None]) + paper * mdl[..., None]
    to_orb = norm(C - mp)
    glow = np.clip(n @ to_orb, 0, 1) ** 1.4
    c += lin([255, 170, 0]) * (1.05 * glow)[..., None]
    c += lin([255, 252, 245]) * (0.7 * np.clip(n @ H, 0, 1) ** 90)[..., None]
    return c * (0.82 + 0.18 * mnz)[..., None]


# ---- Composite back to front ---------------------------------------------
img = tile.copy()
trace = 0.42
back = np.clip(0.45 + 0.55 * smooth(-Rr * 0.3, Rr * 0.3, ring_pt[..., 2] - C[2]), 0, 1) * trace
behind = in_ring & (~inside | (ring_z < orb_z))
img = img * (1 - (ring_a * behind * back)[..., None]) + ring_col * (ring_a * behind * back)[..., None]
for mq, rq in moons:
    if mq[2] < C[2]:
        n, z, a, mnz = moon_geom(mq, rq)
        img = img * (1 - a[..., None]) + moon_color(mq, n, mnz) * a[..., None]
orb_a = 1 - smooth(1 - 1.0 / R * s, 1 + 1.0 / R * s, np.sqrt(r2))
img = img * (1 - orb_a[..., None]) + col * orb_a[..., None]
front = in_ring & inside & (ring_z > orb_z)
img = img * (1 - (ring_a * front * trace)[..., None]) + ring_col * (ring_a * front * trace)[..., None]
for mq, rq in moons:
    if mq[2] >= C[2]:
        n, z, a, mnz = moon_geom(mq, rq)
        img = img * (1 - a[..., None]) + moon_color(mq, n, mnz) * a[..., None]

# ---- Tile finish: bevel light on the top edge, grain ---------------------
rim_band = smooth(0.955, 0.985, sq) * (1 - smooth(0.985, 1.0, sq))
top_edge = rim_band * np.clip(1.2 - (ys - y0) / (y1 - y0) * 2.2, 0, 1)
img = img + lin([255, 244, 225]) * (0.10 * top_edge)[..., None]
bottom_edge = rim_band * np.clip((ys - y0) / (y1 - y0) * 2 - 1.2, 0, 1)
img = img * (1 - 0.35 * bottom_edge)[..., None]

rng = np.random.default_rng(7)
grain = gaussian_filter(rng.normal(0, 1, xs.shape), 0.7 * s)
out = srgb(img) + (grain * 0.012)[..., None]
out = np.clip(out, 0, 1)

alpha = tile_a
rgba = np.concatenate([out, alpha[..., None]], -1)
im = Image.fromarray((rgba * 255 + 0.5).astype(np.uint8)).resize((1024, 1024), Image.LANCZOS)
im.save(OUT)
print("wrote", OUT)
