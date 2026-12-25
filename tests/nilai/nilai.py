"""Sementara: siswa tiruan mengerjakan ujian di Chrome. Hanya server lokal sekali pakai."""
import json, os, re, sys, time
from playwright.sync_api import sync_playwright

base = sys.argv[1]
assert re.fullmatch(r"https://127\.0\.0\.1:[0-9]+", base)
OUT = os.environ["FOTO"]
AXE = open(os.environ["AXE"]).read()
data = {}
nomor = iter(range(2, 61))
HP = dict(viewport={"width": 360, "height": 660}, device_scale_factor=2, has_touch=True, is_mobile=True)
HPB = dict(viewport={"width": 390, "height": 760}, device_scale_factor=2, has_touch=True, is_mobile=True)
PUTAR = dict(viewport={"width": 760, "height": 340}, device_scale_factor=2, has_touch=True, is_mobile=True)
LAB = dict(viewport={"width": 1366, "height": 650}, device_scale_factor=1)
BESAR = dict(viewport={"width": 1920, "height": 950}, device_scale_factor=1)


def save(k, v):
    data[k] = v
    json.dump(data, open(OUT + "/data.json", "w"), ensure_ascii=False, indent=1)


def shot(p, name, wait=450, **kw):
    p.wait_for_timeout(wait)
    p.screenshot(path=f"{OUT}/{name}.png", **kw)


def attempt(name, fn):
    t = time.time()
    try:
        fn()
        print("ok", name, round(time.time() - t, 1), flush=True)
    except Exception as e:
        print("GAGAL", name, str(e)[:900], flush=True)


def masuk(token, dev, dark=False, sheet=None, before=None, start=True, snap=None):
    ctx = B.new_context(base_url=base, ignore_https_errors=True, service_workers="block", timezone_id="Asia/Jakarta", locale="id-ID",
                        color_scheme="dark" if dark else "light", **dev)
    if sheet:
        def h(route):
            r = route.fetch(); j = r.json(); s = j["data"]["sheet"]
            assert len(sheet) == len(s["questions"]), len(s["questions"])
            s["questions"] = sheet
            route.fulfill(response=r, json=j)
        ctx.route("**/exam/content/questions", h)
    p = ctx.new_page(); p.set_default_timeout(9000)
    p.on("pageerror", lambda e: print("PAGEERROR", e, flush=True))
    no = "LT%04d" % next(nomor)
    p.goto("/student/login")
    if snap: shot(p, snap + "-masuk", 900)
    p.locator("#portal-student-token").wait_for()
    p.locator("form:visible input:visible").first.fill(no)
    p.locator("form:visible input[type=password]").fill("siswa123")
    p.get_by_label("Token ujian").fill(token)
    p.locator("form:visible button[type=submit]").click()
    b = p.get_by_role("button", name="Mulai ujian"); b.wait_for()
    if snap:
        shot(p, snap + "-pilih", 900); save(snap + "-pilih-teks", p.locator("main").inner_text())
    if before: before(p)
    if start:
        b.click(); p.locator(".soal .sheet").wait_for(); p.wait_for_timeout(700)
    return p


UKUR = r"""() => {
 const m = document.querySelector('.soal main'), mr = m.getBoundingClientRect(), v = r => ({x:Math.round(r.x),y:Math.round(r.y),w:Math.round(r.width),h:Math.round(r.height)});
 const box = s => { const e = document.querySelector(s); return e ? v(e.getBoundingClientRect()) : null; };
 const first = document.querySelector('.ans .opt,.ans .tile,.ans .slot,.ans .row,.ans .field,.ans .gapin,.ans .hsw');
 const last = [...document.querySelectorAll('.ans .opt,.ans .tile,.ans .slot,.ans .row,.ans .field')].at(-1);
 const small = [...document.querySelectorAll('.soal button,.soal label,.soal input:not([type=radio]):not([type=checkbox])')].filter(e => e.getClientRects().length).map(e => { const r = e.getBoundingClientRect(); return {t:(e.getAttribute('aria-label')||e.innerText||e.className).trim().slice(0,40), w:Math.round(r.width), h:Math.round(r.height)}; }).filter(x => x.w < 44 || x.h < 44);
 const lines = document.querySelector('.q'); const cs = lines ? getComputedStyle(lines) : null;
 return {layout: document.querySelector('.sheet').className, layar: mr.height, isi: m.scrollHeight, kali: +(m.scrollHeight/m.clientHeight).toFixed(2), qTinggi: Math.round(lines?.getBoundingClientRect().height ?? 0), qFont: cs?.fontSize, qLebar: Math.round(lines?.getBoundingClientRect().width ?? 0),
  pertama: first ? Math.round(first.getBoundingClientRect().top - mr.top + m.scrollTop) : null, terakhir: last ? Math.round(last.getBoundingClientRect().bottom - mr.top + m.scrollTop) : null,
  tray: box('.tray'), trayBagian: box('.tray') ? +(box('.tray').h / mr.height).toFixed(2) : null, lebar: document.documentElement.scrollWidth - innerWidth, mainLebar: m.scrollWidth - m.clientWidth, kecil: small.slice(0,14), hd: box('.hd'), ft: box('.ft')};
}"""


def axe(p, key):
    p.evaluate(AXE + "; window.axe = axe;") if False else p.add_script_tag(content=AXE)
    r = p.evaluate("async () => { const r = await axe.run(document, {runOnly:['wcag2a','wcag2aa','wcag21a','wcag21aa','wcag22aa','best-practice']}); return r.violations.map(v => ({id:v.id, dampak:v.impact, bantuan:v.help, n:v.nodes.length, contoh:v.nodes.slice(0,4).map(n => n.target.join(' ')+' | '+(n.any[0]?.message||n.all[0]?.message||n.none[0]?.message||'').slice(0,160))})); }")
    save("axe-" + key, r)


def ke(p, i):
    """Pindah ke soal nomor i memakai kendali yang dilihat siswa."""
    if p.locator(".side .cell").first.is_visible():
        p.locator(".side .cell").nth(i - 1).click()
    else:
        p.get_by_role("button", name="Daftar soal").click()
        p.locator(".dlg .cells .cell").nth(i - 1).click()
    p.wait_for_timeout(350)


def semua(token, dev, pre, nums, shots, **kw):
    p = masuk(token, dev, **kw)
    hasil = {}
    for i in nums:
        ke(p, i); hasil[i] = p.evaluate(UKUR)
        if i in shots: shot(p, f"{pre}-{i:02d}", 250)
    save("ukur-" + pre, hasil)
    return p


par = lambda s: "<p>" + s + "</p>"
PANJANG = ("Sebuah kelompok siswa meneliti pengaruh suhu terhadap laju reaksi antara larutan natrium tiosulfat dan asam klorida. Setiap percobaan memakai volume dan konsentrasi yang sama, "
           "tetapi suhu awalnya berbeda. Waktu dicatat sejak kedua larutan dicampur sampai tanda silang di bawah gelas tidak terlihat lagi.")
TABEL = "<table><tr><th>Percobaan</th><th>Suhu (°C)</th><th>Waktu (s)</th><th>[Na<sub>2</sub>S<sub>2</sub>O<sub>3</sub>] (M)</th><th>[HCl] (M)</th></tr>" + "".join(f"<tr><td>{i}</td><td>{20+10*i}</td><td>{160//i}</td><td>0,20</td><td>1,0</td></tr>" for i in range(1, 6)) + "</table>"
it = lambda *a: [{"html": x} for x in a]
img = {"kind": "image", "file": 0, "width": 860, "height": 589}
img2 = {"kind": "image", "file": 1, "width": 798, "height": 622}
BERAT = [
 {"type": "info", "html": par("Bacaan untuk soal nomor 2 sampai 5.") + par(PANJANG) + par(PANJANG) + TABEL},
 {"type": "single", "html": par(PANJANG) + TABEL + par("Orde reaksi terhadap Na<sub>2</sub>S<sub>2</sub>O<sub>3</sub> dan persamaan laju yang paling sesuai adalah ..."), "options": it(*["v = k[Na<sub>2</sub>S<sub>2</sub>O<sub>3</sub>]<sup>%d</sup>[HCl], sehingga laju menjadi %d kali semula bila konsentrasi dinaikkan dua kali" % (i, 2**i) for i in range(1, 6)])},
 {"type": "single", "html": "Reaksi 2NO₂(g) ⇌ N₂O₄(g) ΔH = −57,2 kJ/mol. Bila [NO₂] = 4 × 10⁻² M dan Kc = 2,5 × 10², arah pergeseran saat suhu dinaikkan adalah …", "options": it("ke kiri, Kc mengecil", "ke kanan, Kc membesar", "tetap, Kc tetap", "ke kiri, Kc tetap")},
 {"type": "multiple", "limit": 3, "html": "Pilih tiga pernyataan yang benar tentang laju reaksi.", "options": it(*[f"Pernyataan {i}: kenaikan suhu memperbesar energi kinetik rata-rata sehingga tumbukan efektif lebih sering terjadi" for i in range(1, 9)])},
 {"type": "words", "html": "Lengkapi paragraf dengan kata yang tersedia.", "text": [[{"html": "Katalis menurunkan "}, {"gap": 0}, {"html": " sehingga laju reaksi "}, {"gap": 1}, {"html": " tanpa mengubah "}, {"gap": 2}, {"html": " reaksi. Pada akhir reaksi, katalis diperoleh "}, {"gap": 3}, {"html": "."}]],
  "options": it("energi aktivasi", "bertambah", "entalpi", "kembali", "berkurang", "energi kinetik", "konsentrasi awal", "habis")},
 {"type": "match", "html": "Pasangkan istilah dengan penjelasannya.", "targets": it("Orde reaksi", "Katalis", "Energi aktivasi", "Tumbukan efektif", "Laju reaksi", "Mekanisme"),
  "options": it("Pangkat konsentrasi pada persamaan laju", "Zat yang mempercepat reaksi tanpa ikut habis", "Energi minimum agar reaksi terjadi", "Tumbukan dengan energi dan arah yang cukup", "Perubahan konsentrasi tiap satuan waktu", "Urutan tahap reaksi elementer")},
 {"type": "place", "html": "Beri nama setiap bagian siklus air pada gambar.", "media": [img], "options": it("Penguapan", "Pengembunan", "Hujan", "Aliran permukaan", "Laut", "Air tanah"),
  "targets": [{"area": a} for a in ([.05, .1, .16, .08], [.45, .05, .16, .08], [.2, .35, .16, .08], [.5, .5, .16, .08], [.75, .85, .16, .08], [.3, .85, .16, .08])]},
 {"type": "place", "html": "Kelompokkan zat berikut.", "options": it("Air", "Emas", "Udara", "Garam dapur", "Air laut", "Besi", "Karbon dioksida", "Kuningan"), "targets": it("Unsur", "Senyawa", "Campuran")},
 {"type": "order", "html": "Urutkan langkah titrasi asam basa.", "options": it(*["Langkah: " + s for s in ("isi buret dengan larutan standar NaOH sampai tanda nol", "ukur 25 mL larutan HCl dengan pipet volumetrik", "tambahkan tiga tetes indikator fenolftalein", "teteskan NaOH sambil labu digoyang perlahan", "hentikan saat warna merah muda pertama bertahan", "baca volume akhir pada buret", "ulangi sampai diperoleh tiga data yang berdekatan")])},
 {"type": "select", "html": "Pilih kata yang tepat.", "text": [[{"html": "Pada reaksi eksoterm, sistem "}, {"gap": 0}, {"html": " kalor, sehingga suhu lingkungan "}, {"gap": 1}, {"html": " dan nilai ΔH bertanda "}, {"gap": 2}, {"html": "."}]], "lists": [["melepas", "menyerap"], ["naik", "turun", "tetap"], ["negatif", "positif"]]},
 {"type": "blanks", "html": "Isi bagian yang kosong.", "text": [[{"html": "Rumus kimia asam sulfat adalah "}, {"gap": 0}, {"html": " dan massa molar relatifnya "}, {"gap": 1}, {"html": " g/mol."}]]},
 {"type": "single", "html": "Gambar mana yang menunjukkan siklus air?", "options": [{"html": h, "media": [m]} for h, m in (("Gambar 1", img), ("Gambar 2", img2), ("Gambar 3", img), ("Gambar 4", img2))]},
 {"type": "single", "html": par("Perhatikan potongan ayat berikut.") + par("بِسْمِ ٱللَّهِ ٱلرَّحْمَٰنِ ٱلرَّحِيمِ") + par("Hukum bacaan pada kata yang digarisbawahi adalah ..."), "options": it("Idgham", "Ikhfa", "Alif lam syamsiyah", "Alif lam qamariyah")},
]


def alur_hp():
    p = masuk("AAA357", HP, snap="hp")
    hasil = {}
    for i in range(1, 14):
        hasil[i] = p.evaluate(UKUR); shot(p, f"hp-a-{i:02d}", 250)
        if i == 1: axe(p, "hp-benarsalah"); save("aria-hp-1", p.locator(".soal").aria_snapshot())
        if i < 13: p.get_by_role("button", name="Berikutnya").click(); p.wait_for_timeout(250)
    save("ukur-hp-a", hasil)
    p.get_by_role("button", name="Selesai", exact=True).click(); shot(p, "hp-kumpul-kosong")
    axe(p, "hp-dialog-kumpul")
    p.get_by_role("button", name="Periksa lagi").click()
    ke(p, 1); p.locator(".opt").first.click()
    ke(p, 3); p.locator(".opt").nth(0).click(); p.locator(".opt").nth(1).click(); shot(p, "hp-a-03-dipilih")
    ke(p, 7); p.locator(".pair .slot").first.click(); shot(p, "hp-a-07-aktif"); p.locator(".piece").first.click(); shot(p, "hp-a-07-terisi")
    ke(p, 11); p.locator(".hsw").click(position={"x": 160, "y": 120}); shot(p, "hp-a-11-ditandai")
    ke(p, 13); p.locator("textarea").tap(); p.locator("textarea").fill("Air laut menguap karena panas matahari. " * 8)
    p.set_viewport_size({"width": 360, "height": 350}); shot(p, "hp-a-13-keyboard"); p.set_viewport_size(HP["viewport"])
    p.get_by_role("button", name="Ragu-ragu").click(); shot(p, "hp-a-13-ragu")
    p.get_by_role("button", name="Daftar soal").click(); shot(p, "hp-daftar"); axe(p, "hp-daftar")
    p.keyboard.press("Escape")
    ke(p, 2); p.locator(".tile .zoom").first.click(); shot(p, "hp-perbesar"); p.keyboard.press("Escape")
    # Sambungan putus: seberapa jauh pilihan bergeser?
    ke(p, 3)
    y = lambda: p.locator(".opt").first.bounding_box()["y"]
    a = y(); p.context.set_offline(True); p.wait_for_timeout(600); b = y(); shot(p, "hp-putus")
    p.context.set_offline(False); p.locator(".pesan.baik").wait_for(timeout=15000); c = y(); shot(p, "hp-tersambung", 100); p.wait_for_timeout(4500)
    save("geser-putus", {"sebelum": a, "putus": b, "tersambung": c, "sesudah": y()})
    # Kumpul saat server tidak menjawab, lalu berhasil
    p.context.route("**/exam/submit", lambda r: r.abort())
    ke(p, 13); p.get_by_role("button", name="Selesai", exact=True).click(); shot(p, "hp-kumpul-sebagian")
    p.get_by_role("dialog").get_by_role("button", name="Kumpulkan").click(); shot(p, "hp-mengirim", 1500)
    p.context.unroute("**/exam/submit"); p.get_by_role("button", name="Coba kirim sekarang").click()
    p.get_by_text("Jawaban sudah terkirim").wait_for(timeout=20000); shot(p, "hp-terkirim", 1200)
    p.get_by_role("button", name="Kembali ke daftar ujian").click(); shot(p, "hp-sesudah", 2500)


def alur_lab():
    p = masuk("AAA357", LAB, snap="lab")
    hasil = {}
    for i in range(1, 14):
        hasil[i] = p.evaluate(UKUR); shot(p, f"lab-a-{i:02d}", 250)
        if i == 3: axe(p, "lab-pilihan")
        if i < 13: p.get_by_role("button", name="Berikutnya").click(); p.wait_for_timeout(200)
    save("ukur-lab-a", hasil)
    p.get_by_role("button", name="Selesai", exact=True).click(); shot(p, "lab-kumpul-kosong")


def keyboard():
    p = masuk("JJJ357", LAB)
    terpilih = lambda: p.evaluate("() => [...document.querySelectorAll('.ans input')].findIndex(x => x.checked)")
    pos = lambda: p.evaluate("() => document.querySelector('.side [aria-current]').innerText")
    r = {}
    p.locator(".opt").nth(1).click(); r["klik B"] = terpilih()
    p.keyboard.press("ArrowDown"); p.wait_for_timeout(200); r["lalu panah bawah"] = terpilih()
    p.keyboard.press("ArrowDown"); p.wait_for_timeout(200); r["panah bawah lagi"] = terpilih()
    p.locator(".opt").nth(1).click(); p.keyboard.press("ArrowRight"); p.wait_for_timeout(200); r["klik B lalu panah kanan"] = [terpilih(), pos()]
    p.locator(".opt").nth(1).click(); p.keyboard.press("d"); p.wait_for_timeout(200); r["klik B lalu huruf d"] = terpilih()
    p.locator(".opt").nth(1).click()
    before = terpilih(); st = p.evaluate("() => document.querySelector('.soal main').scrollTop")
    p.keyboard.press("PageDown"); p.wait_for_timeout(400); r["PageDown"] = [before, terpilih(), st, p.evaluate("() => document.querySelector('.soal main').scrollTop")]
    p.get_by_role("button", name="Berikutnya").click(); p.wait_for_timeout(300)
    r["fokus setelah Berikutnya"] = p.evaluate("() => document.activeElement.innerText || document.activeElement.tagName")
    n = 0; urut = []
    for n in range(1, 95):
        p.keyboard.press("Tab")
        t = p.evaluate("() => { const e = document.activeElement; const c = getComputedStyle(e.closest('label') || e); return [e.tagName, (e.getAttribute('aria-label') || e.innerText || e.type || '').slice(0,40), c.outlineStyle + ' ' + c.outlineWidth, !!e.closest('.ans')]; }")
        urut.append(t)
        if t[3]: break
    r["tab sampai pilihan"] = n; r["urutan"] = urut[:6] + urut[-3:]
    shot(p, "lab-fokus")
    p.locator(".soal main").click(position={"x": 5, "y": 5}); p.keyboard.press("ArrowRight"); p.wait_for_timeout(200); r["panah kanan tanpa fokus"] = pos()
    save("keyboard", r)
    save("nama-waktu", p.locator(".tm").evaluate("e => ({aria: e.getAttribute('aria-label'), teks: e.innerText})"))
    save("aria-lab", p.locator(".soal").aria_snapshot()[:6000])
    shot(p, "lab-i-02")
    ke(p, 45); shot(p, "lab-i-45"); ke(p, 56); shot(p, "lab-i-56"); ke(p, 16); shot(p, "lab-i-16")
    p.set_viewport_size({"width": 683, "height": 325}); shot(p, "lab-zoom200"); save("ukur-zoom200", p.evaluate(UKUR))


def pelanggaran():
    p = masuk("AAA357", HP)
    keluar = "() => { Object.defineProperty(document,'visibilityState',{value:'hidden',configurable:true}); document.dispatchEvent(new Event('visibilitychange')); Object.defineProperty(document,'visibilityState',{value:'visible',configurable:true}); document.dispatchEvent(new Event('visibilitychange')); }"
    p.evaluate(keluar); shot(p, "hp-keluar-1", 1200); p.get_by_role("button", name="Lanjutkan ujian").click(); p.wait_for_timeout(2000)
    p.evaluate(keluar); p.wait_for_timeout(900); shot(p, "hp-keluar-2"); p.get_by_role("button", name="Lanjutkan ujian").click(); p.wait_for_timeout(2000)
    p.evaluate(keluar); shot(p, "hp-terkunci", 1800)


def waktu():
    p = masuk("BBB357", HP)
    p.wait_for_timeout(1300); shot(p, "hp-10menit", 100)
    save("toast-10menit", p.evaluate("() => { const t = document.querySelector('[aria-live=polite].fixed'); const f = document.querySelector('.ft'); const v = r => ({y:Math.round(r.y),h:Math.round(r.height)}); return {toast: t && v(t.getBoundingClientRect()), kaki: v(f.getBoundingClientRect()), menutupi: t ? document.elementFromPoint(innerWidth-60, f.getBoundingClientRect().y+30)?.closest('[role=alert]') !== null : null}; }"))
    p.get_by_role("button", name="Daftar soal").click(); p.get_by_role("button", name="Sembunyi").click(); p.keyboard.press("Escape"); shot(p, "hp-waktu-sembunyi")
    p = masuk("CCC357", HP); shot(p, "hp-5menit"); ke(p, 25); shot(p, "hp-5menit-pasangan")
    p = masuk("CCC357", LAB); shot(p, "lab-5menit")


def habis():
    p = masuk("DDD357", HP)
    ke(p, 13); p.locator("textarea").fill("Jawaban yang belum selesai ditul")
    shot(p, "hp-1menit"); p.get_by_text(re.compile("sudah terkirim|Sedang mengirim")).first.wait_for(timeout=80000); shot(p, "hp-waktu-habis", 1500)


RINGKAS = """() => [...document.querySelectorAll('.ans .opt,.ans .row,.ans .pair,.ans .tile')].map(e => { const r = e.getBoundingClientRect(), m = document.querySelector('.soal main').getBoundingClientRect(); return r.top >= m.top - 2 && r.bottom <= m.bottom + 2; })"""


def paket(token, dev, pre, shots=6):
    p = masuk(token, dev)
    n = int(p.evaluate("() => document.querySelectorAll('.side .cell').length"))
    hasil, foto = {}, {}
    for i in range(1, n + 1):
        ke(p, i); u = p.evaluate(UKUR)
        u["jenis"] = p.evaluate("() => { const a = document.querySelector('.ans'); return a.querySelector('.pairs') ? 'pasangan' : a.querySelector('.seq') ? 'urutan' : a.querySelector('.multi') ? 'banyak' : a.querySelectorAll('.opt').length == 2 ? 'benarsalah' : 'tunggal'; }")
        u["geser"] = p.locator(".ps.rol").count(); u["pilihanAwal"] = p.evaluate(RINGKAS)
        p.locator(".soal main").evaluate("e => e.scrollTo(0, e.scrollHeight)"); u["pilihanAkhir"] = p.evaluate(RINGKAS)
        u["kalimatTanya"] = p.evaluate("() => { const q = document.querySelector('.q'), m = document.querySelector('.soal main').getBoundingClientRect(), l = (q.lastElementChild || q).getBoundingClientRect(); return l.bottom > m.top + 10 && l.top < m.bottom - 10; }")
        k = u["jenis"]
        if foto.get(k, 0) < (2 if k == "tunggal" else 1):
            foto[k] = foto.get(k, 0) + 1; shot(p, f"{pre}-{k}{foto[k]}-akhir", 100)
            p.locator(".soal main").evaluate("e => e.scrollTo(0, 0)"); shot(p, f"{pre}-{k}{foto[k]}-awal", 100)
        hasil[i] = u
    save("ukur-" + pre, hasil)
    return p, hasil


def kimia_hp():
    p, h = paket("KKK357", HP, "hp-kim")
    i = next(k for k, u in h.items() if u["jenis"] == "pasangan"); ke(p, i); p.locator(".pair .slot").first.click(); shot(p, "hp-kim-pasangan-aktif")
    ke(p, 45); p.get_by_role("button", name="Selesai", exact=True).click(); shot(p, "hp-kim-kumpul")
    save("kumpul-45-kosong", p.evaluate("() => { const d = document.querySelector('.dlg'), b = [...d.querySelectorAll('.acts .btn')].at(-1).getBoundingClientRect(); return {tinggiDialog: d.clientHeight, isi: d.scrollHeight, tombolY: Math.round(b.y), layar: innerHeight}; }"))
    p.keyboard.press("Escape"); p.get_by_role("button", name="Daftar soal").click(); shot(p, "hp-kim-daftar")
    p.locator(".dlg .seg button").nth(2).click(); shot(p, "hp-kim-daftar-besar"); p.keyboard.press("Escape")
    i = next(k for k, u in h.items() if u["jenis"] == "tunggal"); ke(p, i); shot(p, "hp-kim-huruf-besar"); save("ukur-huruf-besar", p.evaluate(UKUR))
    b = p.locator(".fig .big"); i = next(k for k in h if (ke(p, k) or b.count()))
    w = p.locator(".fig img").first.bounding_box(); b.first.scroll_into_view_if_needed(); shot(p, "hp-kim-gambar"); b.first.click(); shot(p, "hp-kim-gambar-besar")
    save("perbesar", {"di soal": w["width"], "setelah Perbesar": p.locator(".lbw img").bounding_box()["width"]})
    p.get_by_role("button", name="Perbesar", exact=True).click(); p.get_by_role("button", name="Perbesar", exact=True).click(); shot(p, "hp-kim-gambar-besar2")


def kimia_lab(): paket("KKK357", LAB, "lab-kim")
def info_hp(): paket("JJJ357", HP, "hp-inf")
def info_lab():
    p, h = paket("JJJ357", LAB, "lab-inf"); p.locator(".side").evaluate("e => e.scrollTo(0, 0)"); ke(p, 60); shot(p, "lab-inf-60")
    save("sisi-60", p.evaluate("() => { const s = document.querySelector('.side'), b = s.querySelector('.atur > .btn').getBoundingClientRect(); return {tinggi: s.clientHeight, isi: s.scrollHeight, kumpulkanY: Math.round(b.y), layar: innerHeight}; }"))


def salah_tekan():
    """Sambungan putus tepat sebelum jari menyentuh pilihan."""
    p = masuk("JJJ357", HP); 
    b = p.locator(".opt").nth(3); b.scroll_into_view_if_needed(); p.wait_for_timeout(300); shot(p, "geser-1")
    r = b.bounding_box(); x, y = r["x"] + 80, r["y"] + r["height"] / 2
    kena = lambda: p.evaluate("([x, y]) => { const o = document.elementFromPoint(x, y)?.closest('.opt'); return o ? o.innerText.replace(/\\s+/g, ' ') : null; }", [x, y])
    a = kena(); p.context.set_offline(True); p.wait_for_timeout(500); c = kena(); p.touchscreen.tap(x, y); p.wait_for_timeout(200)
    shot(p, "geser-2"); save("salah-tekan", {"yang dituju": a, "yang ada di titik itu sekarang": c, "titik": [x, y], "terpilih": p.evaluate("() => document.querySelector('.opt:has(input:checked)')?.innerText")})


def panah():
    p = masuk("JJJ357", LAB); ke(p, 2)
    p.locator(".opt").nth(1).click(); p.mouse.move(700, 640); shot(p, "panah-1"); p.keyboard.press("ArrowDown"); shot(p, "panah-2")
    ke(p, 3); p.keyboard.press("Tab"); p.locator(".soal main").click(position={"x": 4, "y": 4}); p.keyboard.press("c")
    save("huruf-tanpa-fokus", p.evaluate("() => document.querySelector('.opt:has(input:checked)')?.innerText"))


def baki():
    p = masuk("AAA357", LAB, sheet=BERAT); ke(p, 6)
    b = p.locator(".ps").bounding_box(); s = lambda: p.evaluate("() => { const t = document.querySelector('.ps'); return {kiri: t.scrollLeft, lebar: t.clientWidth, isi: t.scrollWidth}; }")
    shot(p, "baki-lab-awal"); r = {"awal": s()}; p.mouse.move(b["x"] + 100, b["y"] + 30); p.mouse.wheel(0, 300); p.wait_for_timeout(400); r["roda"] = s()
    r["tersembunyi"] = p.evaluate("() => { const t = document.querySelector('.ps').getBoundingClientRect(); return [...document.querySelectorAll('.piece')].filter(e => e.getBoundingClientRect().left > t.right - 20).map(e => e.innerText); }")
    p.mouse.move(b["x"] + 100, b["y"] + 30); p.mouse.down(); p.mouse.move(b["x"] - 250, b["y"] + 30, steps=8); p.mouse.up(); p.wait_for_timeout(300); r["seret mouse"] = s()
    save("baki-lab", r); shot(p, "baki-lab")


def esai():
    p = masuk("AAA357", HP); ke(p, 13); t = p.locator("textarea"); t.tap(); t.fill("Air laut menguap karena panas matahari. " * 8)
    p.set_viewport_size({"width": 360, "height": 360}); t.press("End"); p.keyboard.press("Control+End"); p.keyboard.type(" Lalu uapnya", delay=20); shot(p, "hp-esai-mengetik")
    save("esai", p.evaluate("() => { const t = document.querySelector('textarea').getBoundingClientRect(), m = document.querySelector('.soal main').getBoundingClientRect(); return {terlihat: Math.round(Math.min(t.bottom, m.bottom) - Math.max(t.top, m.top)), layar: innerHeight}; }"))


def monitor_lama():
    p = masuk("KKK357", dict(viewport={"width": 1024, "height": 620}, device_scale_factor=1)); ke(p, 2); shot(p, "lama-02"); ke(p, 30); shot(p, "lama-30")


def berat(dev, pre, dark=False):
    p = semua("AAA357", dev, pre, range(1, 14), range(1, 14), sheet=BERAT, dark=dark)
    if pre == "hp-b":
        for i in (2, 4, 6, 9, 13):
            ke(p, i); t = p.locator(".loncat .btn")
            if t.count(): t.click(); shot(p, f"hp-b-{i:02d}-jawab")
        ke(p, 4); [p.locator(".opt").nth(i).click() for i in range(3)]; shot(p, "hp-b-04-penuh")
        ke(p, 9); g = p.locator(".sq").nth(1); g.click(); shot(p, "hp-b-09-pindah")
        ke(p, 5); p.locator(".para .slot").first.click(); p.locator(".piece").first.click(); shot(p, "hp-b-05-isi")
        ke(p, 7); p.locator("[data-slot]").first.click(); shot(p, "hp-b-07-aktif")
        ke(p, 10); p.locator(".slot.mn").first.click(); shot(p, "hp-b-10-daftar"); p.keyboard.press("Escape")
        ke(p, 13); axe(p, "hp-arab")
        save("font", p.evaluate("() => document.fonts.size"))


def putar():
    p = masuk("KKK357", PUTAR); ke(p, 2); shot(p, "putar-k-02"); ke(p, 25); shot(p, "putar-k-25")
    save("ukur-putar", p.evaluate(UKUR))


def gelap():
    p = masuk("AAA357", HP, dark=True); p.locator(".opt").first.click(); shot(p, "gelap-hp-01"); axe(p, "gelap-hp"); ke(p, 7); shot(p, "gelap-hp-07")
    p = masuk("KKK357", LAB, dark=True); ke(p, 2); shot(p, "gelap-lab-k-02"); axe(p, "gelap-lab")


def gambar_gagal():
    ctx_done = {}
    def before(p): p.context.route("**/exam/content/files/**", lambda r: r.abort())
    p = masuk("KKK357", HP, before=before); ke(p, 2); shot(p, "hp-gambar-gagal", 1000)
    p.context.unroute("**/exam/content/files/**")


def lambat():
    """HP murah: prosesor 6x lebih lambat dan Wi-Fi 1,5 Mbps."""
    def before(p):
        c = p.context.new_cdp_session(p)
        c.send("Network.emulateNetworkConditions", {"offline": False, "latency": 80, "downloadThroughput": 1.5e6 / 8, "uploadThroughput": 7.5e5 / 8})
        c.send("Emulation.setCPUThrottlingRate", {"rate": 6})
    p = masuk("KKK357", HP, before=before, start=False)
    t = time.time(); p.get_by_role("button", name="Mulai ujian").click(); p.wait_for_timeout(250); shot(p, "hp-memuat", 0)
    p.locator(".soal .sheet").wait_for(timeout=60000); r = {"mulai sampai soal tampil (s)": round(time.time() - t, 2)}
    t = time.time(); p.get_by_role("button", name="Berikutnya").click(); p.locator('main[aria-label="Soal nomor 2"]').wait_for(); r["pindah soal (s)"] = round(time.time() - t, 2)
    save("lambat", r)



def papan_ketik():
    """Keyboard saja: sorotan berpindah, dan hanya Spasi atau Enter yang memilih."""
    p = masuk("KKK357", LAB)
    pilih = lambda: p.evaluate("() => [...document.querySelectorAll('.ans input')].map((x, i) => x.checked ? i : -1).filter(i => i >= 0)")
    fokus = lambda: p.evaluate("() => { const e = document.activeElement; return [[...document.querySelectorAll('.ans input')].indexOf(e), e.matches(':focus-visible')]; }")
    pos = lambda: p.evaluate("() => document.querySelector('.side [aria-current]').innerText")
    gulir = lambda: p.evaluate("() => document.querySelector('.soal main').scrollTop")
    r = {}
    p.locator(".opt").nth(1).click(); r["klik B"] = pilih()
    for k in ("ArrowDown", "ArrowDown", "ArrowUp", "d", "a", " ", "Enter"):
        p.keyboard.press(k); p.wait_for_timeout(120); r.setdefault("sesudah klik", []).append([k, pilih(), gulir(), pos()])
    p.keyboard.press("ArrowRight"); p.wait_for_timeout(300); r["panah kanan"] = pos()
    p.keyboard.press("ArrowLeft"); p.wait_for_timeout(300); r["panah kiri"] = [pos(), pilih()]
    ke(p, 3)
    for n in range(1, 95):
        p.keyboard.press("Tab")
        if fokus()[0] >= 0: break
    r["tab"] = [fokus(), pilih()]
    for k in ("ArrowDown", "ArrowDown", "ArrowUp", "ArrowUp", "ArrowUp", "ArrowDown"):
        p.keyboard.press(k); p.wait_for_timeout(100); r.setdefault("jalan", []).append([k, fokus(), pilih()])
    shot(p, "ketik-sorot"); p.keyboard.press("Enter"); r["Enter"] = pilih()
    p.keyboard.press("ArrowDown"); p.keyboard.press(" "); p.wait_for_timeout(150); r["bawah lalu Spasi"] = pilih(); shot(p, "ketik-pilih")
    p2 = masuk("AAA357", LAB); ke(p2, 3); p = p2
    p.locator(".opt").nth(0).click(); r["banyak klik"] = pilih(); p.keyboard.press(" "); p.keyboard.press("Enter"); p.keyboard.press("ArrowDown"); p.wait_for_timeout(150); r["banyak sesudah Spasi, Enter, bawah"] = pilih()
    save("papan-ketik", r)


def pesan():
    """Tinggi bilah pesan tetap: pilihan tidak bergeser, di setiap ukuran layar."""
    H = {}
    for nama, dev, tok in (("hp", HP, "AAA357"), ("hp320", dict(HP, viewport={"width": 320, "height": 568}), "AAA357"), ("putar", PUTAR, "AAA357"), ("lab", LAB, "AAA357"), ("lama", dict(viewport={"width": 920, "height": 620}, device_scale_factor=1), "AAA357")):
        p = masuk(tok, dev); ke(p, 3)
        y = lambda: round(p.locator(".opt").first.bounding_box()["y"], 1)
        r = {"biasa": y()}; shot(p, f"pesan-{nama}-0")
        p.context.set_offline(True); p.get_by_text("Sambungan terputus").wait_for(); r["putus"] = y(); shot(p, f"pesan-{nama}-1")
        r["kotak"] = p.locator(".pesan").bounding_box(); r["hd"] = p.locator(".hd").bounding_box()["height"]
        r["soal"] = p.locator(".q").bounding_box()["y"]
        p.context.set_offline(False); p.locator(".pesan.baik").wait_for(timeout=15000); r["tersambung"] = y(); shot(p, f"pesan-{nama}-2", 100)
        H[nama] = r; save("pesan", H)
    p = masuk("DDD357", dict(HP, viewport={"width": 320, "height": 568})); shot(p, "pesan-hp320-1menit"); H["1menit"] = p.locator(".pesan").bounding_box(); save("pesan", H)
    p = masuk("CCC357", LAB); shot(p, "pesan-lab-5menit"); p = masuk("CCC357", HP, dark=True); shot(p, "pesan-gelap-5menit")


def sentuh_baki():
    """Baki di HP tetap digeser dengan jari."""
    p = masuk("AAA357", HP, sheet=BERAT); ke(p, 6); shot(p, "baki-hp")
    save("baki-hp", p.evaluate("() => { const t = document.querySelector('.ps'); return {rol: t.className, isi: t.scrollWidth, lebar: t.clientWidth}; }"))
    p = masuk("AAA357", LAB, sheet=BERAT); ke(p, 6)
    p.locator(".piece").last.scroll_into_view_if_needed(); p.locator(".piece").last.click(); p.locator(".pair .slot").first.click(); shot(p, "baki-lab-isi")
    save("baki-lab-isi", p.locator(".pair .slot").first.inner_text())


def guru():
    """Pratinjau guru dengan semua jenis soal; isi soalnya tiruan, layarnya asli."""
    from PIL import Image, ImageDraw
    import io
    im = Image.new("RGB", (860, 589), "#dfeaf5"); d = ImageDraw.Draw(im)
    for k in range(6): d.ellipse([60 + 130 * k, 90 + 60 * k, 180 + 130 * k, 200 + 60 * k], fill=["#27A571", "#4A72D4", "#DD8F24"][k % 3])
    b = io.BytesIO(); im.save(b, "PNG")
    soal = []
    for i, q in enumerate(BERAT + [{"type": "hotspot", "html": "Tandai lingkaran hijau.", "media": [img]}, {"type": "text", "html": "Apa nama proses gas menjadi cair?"}, {"type": "number", "html": "Berapa pH air murni?"}, {"type": "essay", "html": "Jelaskan mengapa es mengapung."}, {"type": "trueFalse", "html": "Air mendidih pada 100 derajat Celsius.", "options": it("True", "False")}]):
        t = q["type"]
        k = {"multiple": {"picks": [0, 2, 3]}, "single": {"picks": [1]}, "trueFalse": {"picks": [0]}, "order": {"order": list(range(7))}, "match": {"slots": [0, 1, 2, 3, 4, 5]}, "words": {"slots": [0, 1, 2, 3]},
             "select": {"slots": [0, 0, 0]}, "blanks": {"accepted": [["H2SO4"], ["98"]]}, "text": {"accepted": [["mengembun", "pengembunan", "kondensasi"]]}, "number": {"rule": "6,5 sampai 7,5"},
             "hotspot": {"areas": [{"correct": True, "shape": "oval", "box": [.07, .15, .14, .19]}]}, "place": {"slots": [0, 1, 2, 3, 4, 5] if i == 6 else [2, 0, 2, 1, 2, 0, 1, 2]}}.get(t, {})
        soal.append({**q, "question_id": "q%d" % i, "group_name": "Laju reaksi" if i < 9 else "Campuran", "points": 0 if t == "essay" else 10, "needs_points": t == "essay", "solution": k})
    for nama, dev, dark in (("hp", HP, False), ("lab", LAB, False), ("lab-gelap", LAB, True)):
        ctx = B.new_context(base_url=base, ignore_https_errors=True, service_workers="block", locale="id-ID", color_scheme="dark" if dark else "light", **dev)
        p = ctx.new_page(); p.set_default_timeout(9000); p.goto("/admin")
        p.locator("form:visible input:visible").first.fill("ltadmin"); p.locator("form:visible input[type=password]").fill("adminpass123"); p.locator("form:visible button[type=submit]").click()
        p.wait_for_timeout(2500); p.goto("/admin/teaching"); p.wait_for_timeout(1500)
        ctx.route(re.compile(r"/api/.*packages/\d+/questions$"), lambda r: r.fulfill(status=200, content_type="application/json", body=json.dumps({"success": True, "status": "success", "message": "", "data": {"show_key": True, "can_edit": True, "questions": soal}})))
        ctx.route(re.compile(r"/api/.*packages/\d+/files/\d+"), lambda r: r.fulfill(status=200, content_type="image/png", body=b.getvalue()))
        p.get_by_role("button", name="Lihat soal").first.click(); p.locator(".soal .sheet").wait_for(); p.wait_for_timeout(500)
        t = p.get_by_role("switch")
        for i in range(1, len(soal) + 1):
            if i == 8 and t.get_attribute("aria-checked") == "true" and nama == "lab": t.click()
            if i == 10 and t.get_attribute("aria-checked") == "false": t.click()
            shot(p, f"guru-{nama}-{i:02d}", 250)
            if i < len(soal): p.get_by_role("button", name="Berikutnya").click()
        if nama == "hp": p.get_by_role("button", name="Daftar soal").click(); shot(p, "guru-hp-daftar")


def seret():
    """Menggeser dengan mouse: pilihan ke tanda di gambar, kata ke kotak, dan baris urutan."""
    p = masuk("AAA357", LAB, sheet=BERAT); r = {}
    def tarik(a, b, dy=0):
        x, y = a.bounding_box(), b.bounding_box()
        p.mouse.move(x["x"] + x["width"] / 2, x["y"] + x["height"] / 2); p.mouse.down()
        p.mouse.move(y["x"] + y["width"] / 2, y["y"] + y["height"] / 2 + dy, steps=12)
    ke(p, 7); tarik(p.locator(".piece").nth(0), p.locator("button.nomor").nth(2)); shot(p, "seret-gambar"); p.mouse.up(); p.wait_for_timeout(300)
    r["gambar"] = p.locator(".pair .slot").all_inner_texts(); shot(p, "seret-gambar-isi")
    ke(p, 5); tarik(p.locator(".piece").nth(1), p.locator(".para .slot").nth(1)); p.mouse.up(); p.wait_for_timeout(300); r["kata"] = p.locator(".para .slot").all_inner_texts()
    ke(p, 9); a = p.locator(".row .tx").all_inner_texts(); tarik(p.locator(".grab").nth(0), p.locator(".row").nth(2)); shot(p, "seret-urutan"); p.mouse.up(); p.wait_for_timeout(300)
    r["urutan"] = [[a.index(t) for t in p.locator(".row .tx").all_inner_texts()]]; shot(p, "seret-urutan-jadi")
    save("seret", r)
    p = masuk("AAA357", PUTAR, sheet=BERAT); [(ke(p, i), shot(p, f"putar-b-{i:02d}")) for i in (4, 6, 7, 9, 12)]


def ulas():
    for nama, dev, dark in (("hp", HP, False), ("lab", LAB, False)):
        ctx = B.new_context(base_url=base, ignore_https_errors=True, service_workers="block", locale="id-ID", **dev)
        soal = []
        for i, q in enumerate(BERAT):
            pilih = q["type"] in ("single", "multiple")
            kunci = {"picks": [0, 2, 3]} if q["type"] == "multiple" else {"picks": [0]} if pilih else {"order": list(range(7))} if q["type"] == "order" else {"slots": [0, 1, 2, 3, 4, 5]} if q["type"] == "match" else None
            jawab = {"picks": [2]} if q["type"] == "single" and i % 2 else {"picks": [0]} if pilih else {"slots": [0, 2, 1, 3, 4, 5]} if q["type"] == "match" else {"order": [1, 0, 2, 3, 4, 5, 6]} if q["type"] == "order" else {}
            hasil = "info" if q["type"] == "info" else "partial" if q["type"] in ("multiple", "match", "order") else "empty" if not jawab else "wrong" if i % 2 else "right"
            soal.append({**q, "media": q.get("media", []) and [], "outcome": hasil, "awarded": 1, "max": 2, "answer": jawab, **({"key": kunci} if kunci else {}), "right_share": 64})
        bagian = {"session_id": 1, "subject": "Kimia", "start_at": "2026-12-20T01:00:00Z", "taken": True, "score": 72, "questions": 13, "right": 5, "partial": 3, "wrong": 3, "empty": 2, "essays": 0, "varied": False, "review": "open"}
        ok = lambda d: json.dumps({"success": True, "status": "success", "message": "", "data": d})
        p = ctx.new_page(); p.set_default_timeout(9000)
        p.goto("/student/login"); p.locator("form:visible input:visible").first.fill("LT%04d" % next(nomor)); p.locator("form:visible input[type=password]").fill("siswa123")
        p.get_by_label("Token ujian").fill("AAA357"); p.locator("form:visible button[type=submit]").click(); p.get_by_role("button", name="Mulai ujian").wait_for()
        ctx.route(re.compile(r"/api/.*student/results$"), lambda r: r.fulfill(status=200, content_type="application/json", body=ok([{"id": 1, "name": "Tryout 1", "sequential": False, "start_at": "2026-12-20T01:00:00Z", "end_at": "2026-12-20T03:00:00Z", "parts": [bagian]}])))
        ctx.route(re.compile(r"/api/.*results/1/parts/1$"), lambda r: r.fulfill(status=200, content_type="application/json", body=ok({"questions": soal})))
        p.goto("/student/results"); b = p.get_by_role("button", name="Lihat pembahasan")
        try: b.wait_for()
        except Exception: shot(p, "ulas-gagal"); raise
        b.click(); p.locator(".soal .sheet").wait_for()
        for i in range(1, 14):
            if i in (2, 3, 4, 6, 9, 13): shot(p, f"ulas-{nama}-{i:02d}", 300)
            if i < 13: p.get_by_role("button", name="Berikutnya").click(); p.wait_for_timeout(100)


with sync_playwright() as pw:
    B = pw.chromium.launch(executable_path=os.environ["AETHER_TEST_CHROME"], ignore_default_args=["--hide-scrollbars"])
    DAFTAR = [salah_tekan, papan_ketik, pesan, alur_hp, alur_lab, ("hp-b", HP), ("lab-b", LAB), ("gelap-b", HP, True), kimia_hp, kimia_lab, info_hp, info_lab, gelap, putar, pelanggaran, waktu, habis, monitor_lama, esai, lambat, gambar_gagal, ulas]
    for f in DAFTAR:
        if isinstance(f, tuple): attempt("berat " + f[0], lambda: berat(f[1], f[0], *f[2:]))
        else: attempt(f.__name__, f)
    B.close()
