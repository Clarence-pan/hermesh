#!/usr/bin/env python3
# 从原始标记生成分叉版图标图层。
#
# 源图 apps/desktop/build/icon-source/mark.png 保持上游那张透明底标记
# （彩色图形约占边长 64%，质心在画布中心）。本脚本只把它上移一小段，
# 再画上底部高光线和文字（桌面 CLARENCEP，工作分支的 iPhone 图标 FOR WORK），
# 不改变图形的缩放，这样 macOS Dock 里的
# 视觉大小与上游一致。背景填色仍由 Icon Composer 的 fill 和
# windows-icons.mjs 负责，图层四角保持透明。
#
# macOS 图层的高光线铺满整幅，系统圆角会把它切齐。
# iOS 图层是满幅方图（不预烘焙圆角），高光线两端收进 squircle 安全区。
import argparse
import ctypes
import os
import struct
import sys
import zlib
from pathlib import Path

ROOT = Path(__file__).resolve().parents[3]
SOURCE = ROOT / "apps/desktop/build/icon-source/mark.png"
MAC_MARK = ROOT / "apps/desktop/build/AppIcon.icon/Assets/mark.png"
IOS_MARK = ROOT / "apps/ios/Hermesh/AppIcon.icon/Assets/mark.png"

N = 1024
# 标记只上移，不缩放。底部留出横幅，顶部仍在圆角安全区内。
NUDGE = 18
LINE_Y = 862
TEXT = "CLARENCEP"
FONT_PX = 58
TRACKING_PX = 26
# Work branch: the second iPhone install carries its own banner.
IOS_TEXT = "FOR WORK"
IOS_FONT_PX = 64
IOS_TRACKING_PX = 30
TEXT_CY = 941
# iOS 圆角半径约占边长 22.37%（HIG 的 squircle 近似）。
SQUIRCLE_RADIUS = 0.2237 * N
# 与 windows-icons.mjs 的圆角方块一致，用来确认横幅不会被 Windows 蒙版切到字。
WIN_MARGIN = 0.06
WIN_RADIUS = 0.22
FILL = (15, 15, 20)  # icon.json 的 srgb 0.06, 0.06, 0.08
LINE_RGB = (236, 238, 242)

c_void = ctypes.c_void_p
c_int = ctypes.c_int
c_double = ctypes.c_double
c_char_p = ctypes.c_char_p


def set_rest(lib, name, rest, *args):
    fn = getattr(lib, name)
    fn.restype = rest
    fn.argtypes = list(args)
    return fn


def read_png(path):
    data = Path(path).read_bytes()
    if data[:8] != b"\x89PNG\r\n\x1a\n":
        raise SystemExit(f"{path} is not a PNG")
    pos = 8
    idat = b""
    w = h = None
    while pos < len(data):
        ln = struct.unpack(">I", data[pos : pos + 4])[0]
        typ = data[pos + 4 : pos + 8]
        chunk = data[pos + 8 : pos + 8 + ln]
        if typ == b"IHDR":
            w, h, bit, color = struct.unpack(">IIBB", chunk[:10])
            if bit != 8 or color != 6 or chunk[12] != 0:
                raise SystemExit(f"{path} must be 8-bit non-interlaced RGBA")
        elif typ == b"IDAT":
            idat += chunk
        pos += 12 + ln
    raw = zlib.decompress(idat)
    stride = w * 4
    out = bytearray(stride * h)
    prev = bytearray(stride)
    i = 0
    for y in range(h):
        f = raw[i]
        i += 1
        row = bytearray(raw[i : i + stride])
        i += stride
        if f == 1:
            for x in range(stride):
                left = row[x - 4] if x >= 4 else 0
                row[x] = (row[x] + left) & 255
        elif f == 2:
            for x in range(stride):
                row[x] = (row[x] + prev[x]) & 255
        elif f == 3:
            for x in range(stride):
                left = row[x - 4] if x >= 4 else 0
                row[x] = (row[x] + ((left + prev[x]) // 2)) & 255
        elif f == 4:
            for x in range(stride):
                a = row[x - 4] if x >= 4 else 0
                b = prev[x]
                c = prev[x - 4] if x >= 4 else 0
                p = a + b - c
                pa, pb, pc = abs(p - a), abs(p - b), abs(p - c)
                pr = a if pa <= pb and pa <= pc else (b if pb <= pc else c)
                row[x] = (row[x] + pr) & 255
        elif f != 0:
            raise SystemExit(f"unsupported PNG filter {f}")
        out[y * stride : (y + 1) * stride] = row
        prev = row
    return w, h, out


def write_png(path, w, h, px):
    def chunk(typ, payload):
        body = typ + payload
        return struct.pack(">I", len(payload)) + body + struct.pack(">I", zlib.crc32(body) & 0xFFFFFFFF)

    ihdr = struct.pack(">IIBBBBB", w, h, 8, 6, 0, 0, 0)
    raw = bytearray()
    stride = w * 4
    for y in range(h):
        raw.append(0)
        raw += px[y * stride : (y + 1) * stride]
    png = b"\x89PNG\r\n\x1a\n" + chunk(b"IHDR", ihdr) + chunk(b"IDAT", zlib.compress(bytes(raw), 9)) + chunk(b"IEND", b"")
    Path(path).write_bytes(png)


def font_file():
    env = os.environ.get("FORKED_ICON_FONT")
    candidates = [
        env,
        "/usr/share/fonts/truetype/macos/Inter-Medium.ttf",
        "/Library/Fonts/Inter-Medium.ttf",
        os.path.expanduser("~/Library/Fonts/Inter-Medium.ttf"),
    ]
    for path in candidates:
        if path and os.path.isfile(path):
            return path
    raise SystemExit("Inter Medium was not found. Set FORKED_ICON_FONT to Inter-Medium.ttf")


class PangoAttribute(ctypes.Structure):
    _fields_ = [("klass", c_void), ("start_index", ctypes.c_uint), ("end_index", ctypes.c_uint)]


def load_library(linux, mac):
    candidates = (f"/opt/homebrew/lib/{mac}", mac, linux) if sys.platform == "darwin" else (linux,)
    for name in candidates:
        try:
            return ctypes.CDLL(name)
        except OSError:
            continue
    return ctypes.CDLL(candidates[-1])


def render_label(text=TEXT, font_px=FONT_PX, tracking_px=TRACKING_PX):
    """用 Inter Medium 画出带字距的标签，返回裁到墨迹边界的 alpha。"""
    fc = load_library("libfontconfig.so.1", "libfontconfig.1.dylib")
    set_rest(fc, "FcConfigAppFontAddFile", c_int, c_void, c_char_p)
    if not fc.FcConfigAppFontAddFile(None, font_file().encode()):
        raise SystemExit(f"fontconfig rejected {font_file()}")

    cairo = load_library("libcairo.so.2", "libcairo.2.dylib")
    pango = load_library("libpango-1.0.so.0", "libpango-1.0.0.dylib")
    pangocairo = load_library("libpangocairo-1.0.so.0", "libpangocairo-1.0.0.dylib")
    gobject = load_library("libgobject-2.0.so.0", "libgobject-2.0.0.dylib")
    set_rest(cairo, "cairo_image_surface_create", c_void, c_int, c_int, c_int)
    set_rest(cairo, "cairo_create", c_void, c_void)
    set_rest(cairo, "cairo_set_source_rgba", None, c_void, c_double, c_double, c_double, c_double)
    set_rest(cairo, "cairo_move_to", None, c_void, c_double, c_double)
    set_rest(cairo, "cairo_image_surface_get_data", ctypes.POINTER(ctypes.c_ubyte), c_void)
    set_rest(cairo, "cairo_image_surface_get_stride", c_int, c_void)
    set_rest(cairo, "cairo_surface_flush", None, c_void)
    set_rest(cairo, "cairo_destroy", None, c_void)
    set_rest(cairo, "cairo_surface_destroy", None, c_void)
    set_rest(pangocairo, "pango_cairo_create_layout", c_void, c_void)
    set_rest(pangocairo, "pango_cairo_show_layout", None, c_void, c_void)
    set_rest(pango, "pango_font_description_from_string", c_void, c_char_p)
    set_rest(pango, "pango_font_description_set_absolute_size", None, c_void, c_double)
    set_rest(pango, "pango_layout_set_font_description", None, c_void, c_void)
    set_rest(pango, "pango_layout_set_text", None, c_void, c_char_p, c_int)
    set_rest(pango, "pango_attr_letter_spacing_new", c_void, c_int)
    set_rest(pango, "pango_attr_list_new", c_void)
    set_rest(pango, "pango_attr_list_insert", None, c_void, c_void)
    set_rest(pango, "pango_layout_set_attributes", None, c_void, c_void)
    set_rest(gobject, "g_object_unref", None, c_void)

    side = 1800
    surface = cairo.cairo_image_surface_create(0, side, side)  # ARGB32
    cr = cairo.cairo_create(surface)
    cairo.cairo_set_source_rgba(cr, 1, 1, 1, 1)
    layout = pangocairo.pango_cairo_create_layout(cr)
    desc = pango.pango_font_description_from_string(b"Inter Medium")
    pango.pango_font_description_set_absolute_size(desc, font_px * 1024)
    pango.pango_layout_set_font_description(layout, desc)
    attr = pango.pango_attr_letter_spacing_new(int(round(tracking_px * 1024)))
    pa = ctypes.cast(attr, ctypes.POINTER(PangoAttribute))
    pa.contents.start_index = 0
    pa.contents.end_index = 0xFFFFFFFF
    attrs = pango.pango_attr_list_new()
    pango.pango_attr_list_insert(attrs, attr)
    pango.pango_layout_set_attributes(layout, attrs)
    pango.pango_layout_set_text(layout, text.encode(), -1)
    cairo.cairo_move_to(cr, 40, 40)
    pangocairo.pango_cairo_show_layout(cr, layout)
    cairo.cairo_surface_flush(surface)
    stride = cairo.cairo_image_surface_get_stride(surface)
    buf = ctypes.string_at(cairo.cairo_image_surface_get_data(surface), stride * side)
    minx = miny = side
    maxx = maxy = 0
    for y in range(side):
        row = buf[y * stride : (y + 1) * stride]
        for x in range(side):
            if row[x * 4 + 3]:
                minx = min(minx, x)
                miny = min(miny, y)
                maxx = max(maxx, x)
                maxy = max(maxy, y)
    if maxx < minx:
        raise SystemExit(f"{text} rendered with no ink")
    cw, ch = maxx - minx + 1, maxy - miny + 1
    crop = bytearray(cw * ch)
    for y in range(ch):
        row = buf[(y + miny) * stride : (y + miny + 1) * stride]
        for x in range(cw):
            crop[y * cw + x] = row[(x + minx) * 4 + 3]
    gobject.g_object_unref(layout)
    cairo.cairo_destroy(cr)
    cairo.cairo_surface_destroy(surface)
    return cw, ch, crop


def shift_up(src, nudge):
    out = bytearray(N * N * 4)
    stride = N * 4
    for y in range(N):
        sy = y + nudge
        if 0 <= sy < N:
            out[y * stride : (y + 1) * stride] = src[sy * stride : (sy + 1) * stride]
    return out


def over(px, i, rgb, sa):
    """sa 为 0..1 的不预乘源，叠到不预乘的 RGBA 上。"""
    if sa <= 0:
        return
    da = px[i + 3] / 255
    out_a = sa + da * (1 - sa)
    if out_a <= 0:
        return
    for c, sc in enumerate(rgb):
        px[i + c] = int(round((sc * sa + px[i + c] * da * (1 - sa)) / out_a))
    px[i + 3] = int(round(out_a * 255))


def squircle_sdf(x, y, n=N, radius=SQUIRCLE_RADIUS):
    """圆角矩形的有符号距离。负值在内部。"""
    cx, cy = x + 0.5, y + 0.5
    half = n / 2 - radius
    dx = abs(cx - n / 2) - half
    dy = abs(cy - n / 2) - half
    ax, ay = max(dx, 0), max(dy, 0)
    return (ax * ax + ay * ay) ** 0.5 + min(max(dx, dy), 0) - radius


def ios_inset():
    """高光线核心所在的几行，都要离 iOS 圆角至少 12px。"""
    for x in range(N // 2):
        if all(squircle_sdf(x, y) < -12 for y in (LINE_Y - 1, LINE_Y, LINE_Y + 1)):
            return x
    raise SystemExit("no iOS inset keeps the highlight inside the squircle")


def paint_line(px, inset, fade):
    x0, x1 = inset, N - inset
    for y in range(max(0, LINE_Y - 2), min(N, LINE_Y + 16)):
        dy = y - LINE_Y
        if -0.7 <= dy <= 0.7:
            base = 0.95 * (1 - abs(dy) / 1.05)
        elif 0.7 < dy <= 14:
            base = 0.20 * ((1 - (dy - 0.7) / 14) ** 1.8)
        else:
            continue
        for x in range(x0, x1):
            f = 1.0
            if fade and inset > 0:
                dist = min(x - x0, x1 - 1 - x)
                if dist < fade:
                    f = max(0.0, dist / fade)
            sheen = 0.94 + 0.06 * (1 - abs(x - N / 2) / (N / 2))
            over(px, (y * N + x) * 4, LINE_RGB, min(1.0, base * f * sheen))


def paint_label(px, label, lw, lh):
    tx = (N - lw) // 2
    ty = int(round(TEXT_CY - lh / 2))
    if tx < 0 or ty < 0 or tx + lw > N or ty + lh > N:
        raise SystemExit(f"{TEXT} does not fit the icon canvas")
    for y in range(lh):
        for x in range(lw):
            a = label[y * lw + x] / 255
            if a <= 0:
                continue
            over(px, ((ty + y) * N + tx + x) * 4, (255, 255, 255), a)
    return tx, ty


def layer(mark, label, lw, lh, inset, fade):
    px = shift_up(mark, NUDGE)
    paint_line(px, inset, fade)
    paint_label(px, label, lw, lh)
    return px


def on_fill(px):
    out = bytearray(N * N * 4)
    for i in range(0, len(out), 4):
        out[i : i + 4] = bytes([*FILL, 255])
        a = px[i + 3] / 255
        if a <= 0:
            continue
        for c in range(3):
            out[i + c] = int(round(a * px[i + c] + (1 - a) * out[i + c]))
    return out


def mask_squircle(canvas, bg):
    out = bytearray(N * N * 4)
    for y in range(N):
        for x in range(N):
            cover = max(0.0, min(1.0, 0.5 - squircle_sdf(x, y)))
            i = (y * N + x) * 4
            for c in range(3):
                out[i + c] = int(round(cover * canvas[i + c] + (1 - cover) * bg[c]))
            out[i + 3] = 255
    return out


def down(img, n, size):
    out = bytearray(size * size * 4)
    step = n / size
    for y in range(size):
        y0, y1 = int(y * step), max(int(y * step) + 1, int((y + 1) * step))
        for x in range(size):
            x0, x1 = int(x * step), max(int(x * step) + 1, int((x + 1) * step))
            acc = [0, 0, 0, 0]
            count = 0
            for yy in range(y0, y1):
                for xx in range(x0, x1):
                    i = (yy * n + xx) * 4
                    for k in range(4):
                        acc[k] += img[i + k]
                    count += 1
            i = (y * size + x) * 4
            for k in range(4):
                out[i + k] = acc[k] // count
    return out


def side_by_side(left, right, n, gap=28, bg=(32, 32, 32)):
    w = n * 2 + gap
    out = bytearray(w * n * 4)
    for y in range(n):
        for x in range(w):
            i = (y * w + x) * 4
            if x < n:
                out[i : i + 4] = left[y * n * 4 + x * 4 : y * n * 4 + x * 4 + 4]
            elif x >= n + gap:
                xx = x - n - gap
                out[i : i + 4] = right[y * n * 4 + xx * 4 : y * n * 4 + xx * 4 + 4]
            else:
                out[i : i + 4] = bytes([*bg, 255])
    return w, out


def win_sdf(mx, my):
    """标记像素映射进 windows-icons.mjs 的圆角方块后的距离。"""
    size = N * (1 - 2 * WIN_MARGIN)
    off = N * WIN_MARGIN
    wx = off + (mx + 0.5) / N * size
    wy = off + (my + 0.5) / N * size
    radius = size * WIN_RADIUS
    cx, cy = wx, wy
    half = size / 2 - radius
    origin = off
    dx = abs(cx - (origin + size / 2)) - half
    dy = abs(cy - (origin + size / 2)) - half
    ax, ay = max(dx, 0), max(dy, 0)
    return (ax * ax + ay * ay) ** 0.5 + min(max(dx, dy), 0) - radius


def glyph_box(px, alpha_min=8):
    minx = miny = N
    maxx = maxy = -1
    for y in range(N):
        row = y * N * 4
        for x in range(N):
            i = row + x * 4
            if px[i + 3] > alpha_min and px[i] + px[i + 1] + px[i + 2] > 30 and px[i] < 220:
                minx = min(minx, x)
                miny = min(miny, y)
                maxx = max(maxx, x)
                maxy = max(maxy, y)
    return minx, miny, maxx, maxy


def check_layer(px, kind, text):
    if px[3] != 0 or px[(N * N - 1) * 4 + 3] != 0:
        raise SystemExit(f"{kind} layer corners must stay transparent")
    text_clear = 10**9
    line_clear = 10**9
    line_core_edge = None
    text_count = 0
    for y in range(N):
        for x in range(N):
            i = (y * N + x) * 4
            r, g, b, a = px[i : i + 4]
            if a < 20 or r < 180 or g < 180 or b < 180:
                continue
            sdf = squircle_sdf(x, y)
            if y > LINE_Y + 18:
                text_count += 1
                text_clear = min(text_clear, -sdf)
                if win_sdf(x, y) > -6:
                    raise SystemExit(f"{kind} {text} is clipped by the Windows rounded square at {x},{y}")
            elif abs(y - LINE_Y) <= 1 and a > 140:
                line_clear = min(line_clear, -sdf)
                if line_core_edge is None:
                    line_core_edge = x
    if text_count < 500:
        raise SystemExit(f"{kind} {text} ink is missing")
    if text_clear < 10:
        raise SystemExit(f"{kind} {text} comes within {text_clear:.1f}px of the squircle")
    if kind == "ios" and line_clear < 8:
        raise SystemExit(f"iOS highlight comes within {line_clear:.1f}px of the squircle")
    if kind == "macos" and (line_core_edge is None or line_core_edge > 1):
        raise SystemExit("macOS highlight must run to the canvas edge so the squircle clips it flush")
    print(f"{kind}: text clearance {text_clear:.1f}px, highlight clearance {line_clear:.1f}px, ink {text_count}")


def same(a, b):
    return a == b


def build(check=False, previews=None):
    w, h, mark = read_png(SOURCE)
    if (w, h) != (N, N):
        raise SystemExit(f"source mark is {w}x{h}, expected {N}x{N}")
    before = glyph_box(mark)
    lw, lh, label = render_label()
    print(f"{TEXT} ink {lw}x{lh} ({lw / N:.3f} of the canvas)")
    if not 0.48 <= lw / N <= 0.58:
        raise SystemExit(f"{TEXT} width drifted; retune FONT_PX / TRACKING_PX")
    if (IOS_TEXT, IOS_FONT_PX, IOS_TRACKING_PX) == (TEXT, FONT_PX, TRACKING_PX):
        iw, ih, ios_label = lw, lh, label
    else:
        iw, ih, ios_label = render_label(IOS_TEXT, IOS_FONT_PX, IOS_TRACKING_PX)
        print(f"{IOS_TEXT} ink {iw}x{ih} ({iw / N:.3f} of the canvas)")
        if not 0.48 <= iw / N <= 0.58:
            raise SystemExit(f"{IOS_TEXT} width drifted; retune IOS_FONT_PX / IOS_TRACKING_PX")
    inset = ios_inset()
    mac = layer(mark, label, lw, lh, inset=0, fade=0)
    ios = layer(mark, ios_label, iw, ih, inset=inset, fade=10)
    after = glyph_box(mac)
    if (after[2] - after[0], after[3] - after[1]) != (before[2] - before[0], before[3] - before[1]):
        raise SystemExit(f"mark scale changed: {before} -> {after}")
    if after[1] != before[1] - NUDGE:
        raise SystemExit(f"mark was not nudged by {NUDGE}px ({before} -> {after})")
    check_layer(mac, "macos", TEXT)
    check_layer(ios, "ios", IOS_TEXT)
    if check:
        for path, expect in ((MAC_MARK, mac), (IOS_MARK, ios)):
            _, _, got = read_png(path)
            if not same(got, expect):
                raise SystemExit(f"{path} does not match the generator; run node apps/desktop/scripts/forked-icon.mjs")
        print("forked icon layers match the generator")
    else:
        write_png(MAC_MARK, N, N, mac)
        write_png(IOS_MARK, N, N, ios)
        print(f"wrote {MAC_MARK.relative_to(ROOT)}")
        print(f"wrote {IOS_MARK.relative_to(ROOT)}")
    if previews:
        write_previews(Path(previews), mark, mac, ios)


def write_previews(directory, source, mac, ios):
    directory.mkdir(parents=True, exist_ok=True)
    bg = (214, 208, 190)
    plain = bytearray(N * N * 4)
    plain[:] = source
    before_sq = mask_squircle(on_fill(plain), bg)
    mac_sq = mask_squircle(on_fill(mac), bg)
    ios_sq = mask_squircle(on_fill(ios), bg)
    before_flat = on_fill(plain)
    ios_flat = on_fill(ios)
    size = 640

    def pair(left, right, name):
        w, img = side_by_side(down(left, N, size), down(right, N, size), size)
        write_png(directory / name, w, size, img)

    pair(before_sq, mac_sq, "icon-macos-before-after.png")
    pair(before_flat, ios_flat, "icon-ios-before-after.png")
    write_png(directory / "icon-ios-squircle.png", N, N, ios_sq)
    write_png(directory / "icon-ios-squircle-180.png", 180, 180, down(ios_sq, N, 180))
    print(f"wrote previews in {directory}")


def main():
    parser = argparse.ArgumentParser(description="Regenerate the forked Hermesh icon layers")
    parser.add_argument("--check", action="store_true", help="compare committed layers to this generator")
    parser.add_argument("--previews", help="also write before/after preview PNGs into this directory")
    args = parser.parse_args()
    try:
        build(check=args.check, previews=args.previews)
    except SystemExit as exc:
        if exc.code not in (None, 0):
            print(exc.code if isinstance(exc.code, str) else "forked icon generation failed", file=sys.stderr)
            if isinstance(exc.code, str):
                raise SystemExit(1)
        raise


if __name__ == "__main__":
    main()
