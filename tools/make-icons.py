#!/usr/bin/env python3
"""Draws the FullControl icon (a monitor with a cursor on indigo) and writes every copy of it:
docs/images/icon.png, agent/winres/ (Windows program and installer), the Android adaptive icon, and the iOS app icon.
Run from the repo root: python3 tools/make-icons.py. Plain Python, no libraries."""
import struct, zlib

CURSOR = [(0.405, 0.295), (0.405, 0.555), (0.468, 0.500), (0.510, 0.590), (0.562, 0.566), (0.520, 0.478), (0.600, 0.470)]


def rrect(x, y, x0, y0, x1, y1, r):
    cx = min(max(x, x0 + r), x1 - r)
    cy = min(max(y, y0 + r), y1 - r)
    return (x - cx) ** 2 + (y - cy) ** 2 <= r * r and x0 <= x <= x1 and y0 <= y <= y1


def inpoly(x, y, P):
    c, j = False, len(P) - 1
    for i in range(len(P)):
        (xi, yi), (xj, yj) = P[i], P[j]
        if (yi > y) != (yj > y) and x < (xj - xi) * (y - yi) / (yj - yi) + xi:
            c = not c
        j = i
    return c


def monitor(x, y):
    return rrect(x, y, .20, .22, .80, .64, .045) or rrect(x, y, .455, .63, .545, .745, 0) or rrect(x, y, .33, .735, .67, .785, .025)


def pixel(x, y):
    if not rrect(x, y, 0, 0, 1, 1, .22):
        return (0, 0, 0, 0)
    top, bot = (0x6B, 0x69, 0xE8), (0x4B, 0x49, 0xC9)
    if monitor(x, y):
        if rrect(x, y, .24, .26, .76, .60, .025):
            return (255, 255, 255, 255) if inpoly(x, y, CURSOR) else (0x2E, 0x2C, 0x8A, 255)
        return (255, 255, 255, 255)
    return tuple(int(top[i] * (1 - y) + bot[i] * y) for i in range(3)) + (255,)


def png(n, ss=3):
    raw = bytearray()
    for j in range(n):
        raw.append(0)
        for i in range(n):
            acc = [0, 0, 0, 0]
            for sy in range(ss):
                for sx in range(ss):
                    r, g, b, a = pixel((i + (sx + .5) / ss) / n, (j + (sy + .5) / ss) / n)
                    acc[0] += r * a; acc[1] += g * a; acc[2] += b * a; acc[3] += a
            a = acc[3]
            raw += bytes(4) if a == 0 else bytes([acc[0] // a, acc[1] // a, acc[2] // a, a // (ss * ss)])

    def chunk(t, d):
        c = struct.pack('>I', len(d)) + t + d
        return c + struct.pack('>I', zlib.crc32(t + d))
    return b'\x89PNG\r\n\x1a\n' + chunk(b'IHDR', struct.pack('>IIBBBBB', n, n, 8, 6, 0, 0, 0)) + chunk(b'IDAT', zlib.compress(bytes(raw), 9)) + chunk(b'IEND', b'')


def png_ios(n, ss=2):
    """A full-bleed square with no transparency, which is what iOS wants for an app icon (iOS rounds the corners itself)."""
    raw = bytearray()
    for j in range(n):
        raw.append(0)
        for i in range(n):
            acc = [0, 0, 0]
            for sy in range(ss):
                for sx in range(ss):
                    x, y = (i + (sx + .5) / ss) / n, (j + (sy + .5) / ss) / n
                    if monitor(x, y):
                        if rrect(x, y, .24, .26, .76, .60, .025):
                            c = (255, 255, 255) if inpoly(x, y, CURSOR) else (0x2E, 0x2C, 0x8A)
                        else:
                            c = (255, 255, 255)
                    else:
                        top, bot = (0x6B, 0x69, 0xE8), (0x4B, 0x49, 0xC9)
                        c = tuple(int(top[k] * (1 - y) + bot[k] * y) for k in range(3))
                    for k in range(3):
                        acc[k] += c[k]
            raw += bytes(a // (ss * ss) for a in acc)

    def chunk(t, d):
        c = struct.pack('>I', len(d)) + t + d
        return c + struct.pack('>I', zlib.crc32(t + d))
    return b'\x89PNG\r\n\x1a\n' + chunk(b'IHDR', struct.pack('>IIBBBBB', n, n, 8, 2, 0, 0, 0)) + chunk(b'IDAT', zlib.compress(bytes(raw), 9)) + chunk(b'IEND', b'')


def ico(sizes):
    images = [png(n) for n in sizes]
    head = struct.pack('<HHH', 0, 1, len(sizes))
    offset = 6 + 16 * len(sizes)
    entries = b''
    for n, data in zip(sizes, images):
        entries += struct.pack('<BBBBHHII', n % 256, n % 256, 0, 0, 1, 32, len(data), offset)
        offset += len(data)
    return head + entries + b''.join(images)


def android_foreground():
    def m(p): return (30 + p[0] * 48, 30 + p[1] * 48)
    f = lambda v: ('%.2f' % v).rstrip('0').rstrip('.')

    def rr(x0, y0, x1, y1, r):
        X0, Y0 = m((x0, y0)); X1, Y1 = m((x1, y1)); R = r * 48
        return (f"M{f(X0 + R)},{f(Y0)}H{f(X1 - R)}A{f(R)},{f(R)} 0 0 1 {f(X1)},{f(Y0 + R)}V{f(Y1 - R)}A{f(R)},{f(R)} 0 0 1 {f(X1 - R)},{f(Y1)}"
                f"H{f(X0 + R)}A{f(R)},{f(R)} 0 0 1 {f(X0)},{f(Y1 - R)}V{f(Y0 + R)}A{f(R)},{f(R)} 0 0 1 {f(X0 + R)},{f(Y0)}Z")
    cur = "M" + " L".join("%.2f,%.2f" % m(p) for p in CURSOR) + "Z"
    path = lambda color, d: f'    <path android:fillColor="{color}" android:pathData="{d}" />\n'
    return ('<vector xmlns:android="http://schemas.android.com/apk/res/android"\n'
            '    android:width="108dp" android:height="108dp" android:viewportWidth="108" android:viewportHeight="108">\n'
            + path("#FFFFFF", rr(.20, .22, .80, .64, .045)) + path("#FFFFFF", rr(.455, .63, .545, .745, 0.0))
            + path("#FFFFFF", rr(.33, .735, .67, .785, .025)) + path("#2E2C8A", rr(.24, .26, .76, .60, .025)) + path("#FFFFFF", cur) + '</vector>\n')


if __name__ == '__main__':
    open('docs/images/icon.png', 'wb').write(png(512))
    open('agent/winres/icon.ico', 'wb').write(ico([16, 32, 48, 256]))  # for the installer
    for n in (256, 48, 32, 16):  # for the program itself (go-winres reads PNGs)
        open(f'agent/winres/icon{n}.png', 'wb').write(png(n))
    import os
    os.makedirs('ios/FullControl/Assets.xcassets/AppIcon.appiconset', exist_ok=True)
    open('ios/FullControl/Assets.xcassets/AppIcon.appiconset/icon-1024.png', 'wb').write(png_ios(1024))  # iOS app icon
    open('app/src/main/res/drawable/ic_launcher_foreground.xml', 'w').write(android_foreground())
