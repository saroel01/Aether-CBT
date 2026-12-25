"""Gambar pengganti: tabel data dengan ukuran asli gambar di paket (berkas aslinya tidak ada di repo)."""
import json, os, sys
from PIL import Image, ImageDraw, ImageFont
root = sys.argv[1]
font = "/usr/share/fonts/truetype/dejavu/DejaVuSans.ttf"
for path, (w, h) in json.load(sys.stdin).items():
    w, h = w or 800, h or 400
    im = Image.new("RGB", (w, h), "white"); d = ImageDraw.Draw(im)
    f = ImageFont.truetype(font, 15) if os.path.exists(font) else ImageFont.load_default(15)
    rows = max(3, min(9, h // 40)); cols = 5; rh = (h - 4) / rows; cw = (w - 4) / cols
    for r in range(rows):
        for c in range(cols):
            x, y = 2 + c * cw, 2 + r * rh
            d.rectangle([x, y, x + cw, y + rh], outline="#555", fill="#dfe6f3" if r == 0 else "white")
            t = ["Percobaan", "Massa (g)", "Volume (mL)", "Suhu (°C)", "Laju"][c] if r == 0 else ["Uji %d" % r, "%.2f" % (r * 1.75), "%d" % (r * 125), "%d" % (20 + r * 5), "%.1e" % (r * 2.5e-3)][c]
            d.text((x + 10, y + rh / 2 - 9), t, fill="#111", font=f)
    p = os.path.join(root, path); os.makedirs(os.path.dirname(p), exist_ok=True)
    im.convert("RGB").save(p)
