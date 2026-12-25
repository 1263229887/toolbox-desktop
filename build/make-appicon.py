#!/usr/bin/env python3
"""生成旧版星芒图标，避免覆盖新版工具箱原图 build/appicon.png。"""
import math

import numpy as np
from PIL import Image, ImageDraw, ImageFilter

OUT = "build/appicon-legacy.png"
S = 1024
SS = 4  # 4 倍超采样后缩回 1024，保证曲线边缘没有锯齿
W = S * SS
BODY = 824
B = BODY * SS
M = (W - B) / 2

ACCENT_TOP = (0x63, 0x82, 0xF6)
ACCENT_BOTTOM = (0x30, 0x4D, 0xD0)


def squircle_alpha(size, n=5.0, soft=0.006):
    a = size / 2
    y, x = np.mgrid[0:size, 0:size].astype(np.float32)
    x = (x - a + 0.5) / a
    y = (y - a + 0.5) / a
    f = np.abs(x) ** n + np.abs(y) ** n
    return np.clip((1.0 - f) / soft, 0.0, 1.0)


def pad(alpha):
    out = np.zeros((W, W), dtype=np.float32)
    off = int(round(M))
    out[off : off + alpha.shape[0], off : off + alpha.shape[1]] = alpha
    return out


def vertical_alpha(size, top, bottom):
    t = np.linspace(0.0, 1.0, size, dtype=np.float32)[:, None]
    a = top + (bottom - top) * t
    return np.repeat(a, size, axis=1)


def color_layer(alpha, rgb_top, rgb_bottom=None):
    """按 alpha 遮罩生成一张 RGBA 图层，颜色可做上下渐变。"""
    size = alpha.shape[0]
    if rgb_bottom is None:
        rgb_bottom = rgb_top
    t = np.linspace(0.0, 1.0, size, dtype=np.float32)[:, None, None]
    top = np.array(rgb_top, dtype=np.float32)
    bottom = np.array(rgb_bottom, dtype=np.float32)
    if top.max() > 1.0:
        top, bottom = top / 255.0, bottom / 255.0
    rgb = top * (1 - t) + bottom * t
    rgb = np.repeat(rgb, size, axis=1)
    out = np.zeros((size, size, 4), dtype=np.float32)
    out[..., :3] = rgb
    out[..., 3] = alpha
    return out


def over(dst, src):
    """src 以 alpha 合成到 dst 之上（均为 float RGBA）。"""
    a = src[..., 3:4]
    dst[..., :3] = src[..., :3] * a + dst[..., :3] * (1 - a)
    dst[..., 3] = a[..., 0] + dst[..., 3] * (1 - a[..., 0])
    return dst


def sparkle_points(cx, cy, r, inner=0.17, steps=48):
    """四角星：四个尖角之间用二次贝塞尔收成内凹的弧线。"""
    tips = [(0, -r), (r, 0), (0, r), (-r, 0)]
    pts = []
    for i in range(4):
        (x0, y0), (x1, y1) = tips[i], tips[(i + 1) % 4]
        ang = math.radians(45 + 90 * i)
        cpx, cpy = cx + r * inner * math.cos(ang), cy + r * inner * math.sin(ang)
        for k in range(steps + 1):
            t = k / steps
            pts.append(
                (
                    (1 - t) ** 2 * (cx + x0) + 2 * (1 - t) * t * cpx + t * t * (cx + x1),
                    (1 - t) ** 2 * (cy + y0) + 2 * (1 - t) * t * cpy + t * t * (cy + y1),
                )
            )
    return pts


def glyph_mask():
    """大星芒居中略偏左下，右上一颗中等，左下一颗小，和应用内 sparkles 标识同构图。"""
    c = W / 2
    img = Image.new("L", (W, W), 0)
    draw = ImageDraw.Draw(img)
    draw.polygon(sparkle_points(c - 0.015 * B, c + 0.02 * B, 0.29 * B), fill=255)
    draw.polygon(sparkle_points(c + 0.27 * B, c - 0.26 * B, 0.085 * B, inner=0.2), fill=255)
    draw.polygon(sparkle_points(c - 0.28 * B, c + 0.27 * B, 0.055 * B, inner=0.2), fill=255)
    return np.asarray(img, dtype=np.float32) / 255.0


def main():
    outer = pad(squircle_alpha(B))
    rim_w = 10 * SS
    inner = pad(squircle_alpha(B - 2 * rim_w))

    # 底：强调色上下渐变
    canvas = color_layer(outer, ACCENT_TOP, ACCENT_BOTTOM)

    # 顶部柔光：光源在上方，让方块有体积感
    yy, xx = np.mgrid[0:W, 0:W].astype(np.float32)
    d = np.sqrt(((xx - W * 0.5) / (W * 0.75)) ** 2 + ((yy - W * 0.05) / (W * 0.62)) ** 2)
    glow = np.clip(1.0 - d, 0.0, 1.0) ** 2 * 0.22 * outer
    canvas[..., :3] += glow[..., None] * (np.array([1.0, 1.0, 1.0]) - canvas[..., :3])

    # 边缘高光：贴着方块内沿的一圈细描边，上亮下暗
    rim = np.clip(outer - inner, 0.0, 1.0) * vertical_alpha(W, 0.42, 0.08)
    canvas = over(canvas, color_layer(rim, (1.0, 1.0, 1.0)))

    # 星芒：先一层柔和投影把图形从底色上托起来，再叠白色主体
    glyph = glyph_mask()
    shadow = np.asarray(
        Image.fromarray((glyph * 255).astype(np.uint8)).filter(ImageFilter.GaussianBlur(9 * SS)), dtype=np.float32
    ) / 255.0
    shadow = np.roll(shadow, int(4 * SS), axis=0) * 0.38 * outer
    canvas = over(canvas, color_layer(shadow, (0.05, 0.10, 0.30)))

    canvas = over(canvas, color_layer(glyph, (1.0, 1.0, 1.0), (0.93, 0.95, 1.0)))

    # 缩放时按预乘 Alpha 处理，否则透明区的黑色会渗进边缘形成一圈暗线
    a = canvas[..., 3:4]
    premul = canvas[..., :3] * a
    to_img = lambda arr: Image.fromarray(np.clip(arr * 255, 0, 255).astype(np.uint8))
    small = [np.asarray(to_img(c).resize((S, S), Image.LANCZOS), dtype=np.float32) / 255.0 for c in (premul[..., 0], premul[..., 1], premul[..., 2], a[..., 0])]
    alpha = small[3][..., None]
    rgb = np.stack(small[:3], axis=-1) / np.maximum(alpha, 1e-6)
    out = np.concatenate([np.clip(rgb, 0, 1), alpha], axis=-1)
    img = to_img(out)
    img.save(OUT, optimize=True)
    print(f"wrote {OUT} {img.size}")


if __name__ == "__main__":
    main()
