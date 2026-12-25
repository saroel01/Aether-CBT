"""Sementara: siswa tiruan mengerjakan ujian di Chrome. Hanya server lokal sekali pakai."""
import json, os, re, sys, time
from playwright.sync_api import sync_playwright

base = sys.argv[1]
assert re.fullmatch(r"https://127\.0\.0\.1:[0-9]+", base)
OUT = os.environ["FOTO"]
AXE = open(os.environ["AXE"]).read()
data = {}
nomor = iter(range(2, 31))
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
    ke(p, 11); p.locator(".hsw").click(position={"x": 200, "y": 150}); shot(p, "hp-a-11-ditandai")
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
    p.context.set_offline(False); p.locator(".strip.baik").wait_for(timeout=15000); c = y(); shot(p, "hp-tersambung", 100); p.wait_for_timeout(4500)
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
    p.locator(".tm").click(); shot(p, "hp-waktu-sembunyi")
    p = masuk("CCC357", HP); shot(p, "hp-5menit"); ke(p, 25); shot(p, "hp-5menit-pasangan")
    p = masuk("CCC357", LAB); shot(p, "lab-5menit"); p.locator(".tm").click(); shot(p, "lab-5menit-tekan")


def habis():
    p = masuk("DDD357", HP)
    ke(p, 13); p.locator("textarea").fill("Jawaban yang belum selesai ditul")
    shot(p, "hp-1menit"); p.get_by_text(re.compile("sudah terkirim|Sedang mengirim")).first.wait_for(timeout=80000); shot(p, "hp-waktu-habis", 1500)


def kimia_hp():
    p = semua("KKK357", HP, "hp-k", range(1, 81), (1, 2, 5, 12, 20, 25, 30, 66, 73))
    ke(p, 2); p.locator(".soal main").evaluate("e => e.scrollTo(0, e.scrollHeight)"); shot(p, "hp-k-02-bawah")
    ke(p, 25); p.locator(".soal main").evaluate("e => e.scrollTo(0, e.scrollHeight)"); shot(p, "hp-k-25-bawah"); p.locator(".pair .slot").first.click(); shot(p, "hp-k-25-aktif")
    ke(p, 2); p.locator(".fig .big").click(); shot(p, "hp-k-02-besar"); p.keyboard.press("Escape")
    ke(p, 80); p.get_by_role("button", name="Selesai", exact=True).click(); shot(p, "hp-k-kumpul")
    save("kumpul-80-kosong", p.evaluate("() => { const d = document.querySelector('.dlg'), b = [...d.querySelectorAll('.acts .btn')].at(-1).getBoundingClientRect(); return {tinggiDialog: d.clientHeight, isi: d.scrollHeight, tombolY: Math.round(b.y), layar: innerHeight}; }"))
    p.keyboard.press("Escape"); p.get_by_role("button", name="Daftar soal").click(); shot(p, "hp-k-daftar")
    p.get_by_role("button", name="Sangat besar").click(); shot(p, "hp-k-daftar-besar"); p.keyboard.press("Escape"); ke(p, 2); shot(p, "hp-k-02-huruf-besar"); save("ukur-huruf-besar", p.evaluate(UKUR))


def kimia_lab():
    p = semua("KKK357", LAB, "lab-k", range(1, 81), (1, 2, 5, 12, 25, 30))
    ke(p, 2); p.locator(".soal main").evaluate("e => e.scrollTo(0, e.scrollHeight)"); shot(p, "lab-k-02-bawah")


def berat(dev, pre, dark=False):
    p = semua("AAA357", dev, pre, range(1, 14), range(1, 14), sheet=BERAT, dark=dark)
    if pre == "hp-b":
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


with sync_playwright() as pw:
    B = pw.chromium.launch(executable_path=os.environ["AETHER_TEST_CHROME"])
    attempt("alur_hp", alur_hp); attempt("alur_lab", alur_lab); attempt("keyboard", keyboard); attempt("pelanggaran", pelanggaran); attempt("waktu", waktu)
    attempt("kimia_hp", kimia_hp); attempt("kimia_lab", kimia_lab)
    attempt("berat_hp", lambda: berat(HP, "hp-b")); attempt("berat_lab", lambda: berat(LAB, "lab-b"))
    attempt("putar", putar); attempt("gelap", gelap); attempt("gambar_gagal", gambar_gagal); attempt("lambat", lambat); attempt("habis", habis)
    B.close()
