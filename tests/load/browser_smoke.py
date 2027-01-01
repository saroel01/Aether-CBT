"""Driven by TestBrowserSmoke, against its disposable local school only."""

import csv
import os
import re
import sqlite3
import sys
import time
from datetime import datetime, timedelta, timezone
from pathlib import Path

from playwright.sync_api import expect, sync_playwright

# A quiz made in Aether Quiz Crafter with every type of question.
CRAFTER_ZIP = Path(__file__).resolve().parents[2] / "internal/crafter/testdata/ujian.zip"
CRAFTER_SCORE = ("mixed", 16)  # graded by the server; the essay waits for the teacher


def login(browser, path, username, password, token=None):
    ctx = browser.new_context(base_url=base, ignore_https_errors=True,
                              service_workers="block", timezone_id="Asia/Jakarta")
    ctx.route("**/*", lambda r: r.continue_() if r.request.url.startswith(base + "/") else r.abort())
    page = ctx.new_page()
    page.set_default_timeout(12000)
    page.on("pageerror", lambda err: page_errors.append(err))
    page.goto(path)
    form = page.locator("form:visible").first
    form.locator("input:visible").first.fill(username)
    form.locator("input[type=password]").fill(password)
    if token:
        form.get_by_label("Token ujian").fill(token)
    form.locator("button[type=submit]").click()
    return page


def smoke(browser, db):
    admin = login(browser, "/admin", "ltadmin", "adminpass123")
    admin.locator('a[href="/admin/students"]').first.wait_for(state="attached")
    admin.goto("/admin/exam-sessions")
    row = admin.get_by_role("listitem").filter(has_text="Gelombang LT")
    row.get_by_role("button", name="Aktifkan", exact=True).click()
    row.get_by_role("button", name="Aktifkan", exact=True).wait_for(state="detached")
    row.get_by_role("button", name="Salin token").wait_for()
    print("Admin activated scheduled wave.")
    monitor = admin.context.new_page()
    monitor.goto(row.get_by_role("link", name="Pantau", exact=True).get_attribute("href"))
    monitor.get_by_text("Peserta 0001", exact=True).first.wait_for()
    monitor.get_by_role("button", name="Tampilkan token").wait_for()
    monitor.close()
    print("Admin monitored every student of the wave.")
    teacher = login(browser, "/teacher/login", "lt-teacher-1", "siswa123")
    teacher.get_by_role("button", name="Buka ruang", exact=True).click()
    teacher.get_by_text("Peserta 0001", exact=True).first.wait_for()
    print("Teacher opened assigned room.")
    student = login(browser, "/student/login", "LT0001", "siswa123", "LAN357")
    student.get_by_role("button", name="Mulai ujian").click()
    student.get_by_text("Jakarta", exact=True).click()
    student.reload()  # as after a power cut
    student.get_by_role("radio", name="Jakarta", checked=True).wait_for()
    student.get_by_role("button", name="Selesai").click()
    student.get_by_role("dialog").get_by_role("button", name="Kumpulkan").click()
    dialog = student.get_by_role("dialog")
    code = dialog.get_by_text("Kode tanda terima:")
    code.wait_for(state="attached")  # folded away until somebody needs it
    receipt = code.text_content().split(":", 1)[1].strip()
    if not receipt:
        raise AssertionError("Missing receipt")
    deadline = time.monotonic() + 10
    while time.monotonic() < deadline:
        rows = db.execute("SELECT receipt_id, status, score_source, skor FROM hasil_tes").fetchall()
        if rows == [(receipt, "submitted", "server", 10)]:
            print("Student receipt and persisted grade match.")
            break
        time.sleep(0.1)
    else:
        raise AssertionError("Expected exactly one graded result with the student's receipt")

    row.locator(".more button").click()
    admin.get_by_role("menuitem", name="Ubah jadwal", exact=True).click()
    admin.get_by_label("Status jadwal").click()
    admin.get_by_role("option", name="Selesai", exact=True).click()
    admin.get_by_role("button", name="Simpan perubahan").click()
    row.wait_for(state="detached")
    admin.get_by_role("radio", name=re.compile(r"^Selesai \d+$")).click()
    row.get_by_text("Selesai", exact=True).wait_for()
    print("Admin closed the wave.")

    admin.goto("/admin/results")
    result = admin.get_by_role("row").filter(has_text="Peserta 0001")
    expect(result.locator('[data-label="Nilai"] strong')).to_have_text("100,0", timeout=12000)
    admin.get_by_role("button", name="Unduh", exact=True).click()
    recap = admin.get_by_role("dialog", name="Unduh nilai")
    recap.get_by_role("radiogroup", name="Bentuk berkas rekap nilai").get_by_role("radio", name="CSV").click()
    with admin.expect_download() as report:
        recap.get_by_role("button", name="Unduh", exact=True).first.click()
    download = report.value
    assert download.suggested_filename == "rekap_hasil_ujian.csv", download.suggested_filename
    with Path(download.path()).open(encoding="utf-8-sig", newline="") as data:
        entries = list(csv.DictReader(data))
    assert len(entries) == 1, "Expected only the synthetic participant in the recap"
    row = entries[0]
    assert row["NO_ID"] == "LT0001" and row["NAMA_PESERTA"] == "Peserta 0001", "Wrong participant in recap"
    assert row["JENIS"] == "Ujian semester" and row["NAMA_UJIAN"], "Kind or name of the exam missing in recap"
    assert row["GELOMBANG"] == "Gelombang LT", "Wrong wave in recap"
    assert float(row["NILAI"].replace(",", ".")) == 100, "CSV grade differs from Results or the stored grade"
    print("Admin saw the final grade and downloaded the result recap.")

    admin.goto("/admin/documents")
    admin.get_by_role("heading", name="Dokumen ujian", exact=True).wait_for()
    admin.get_by_role("heading", name="Ruang 1", exact=True).wait_for()
    with (
        admin.expect_download() as paper,
        admin.expect_response(lambda r: "/exam-documents/attendance-form?" in r.url) as response,
    ):
        admin.get_by_role("button", name="Cetak daftar hadir", exact=True).click()
    assert response.value.ok, response.value.status
    assert response.value.headers["content-type"].split(";")[0] == "application/pdf"
    pdf = paper.value
    assert pdf.suggested_filename == "daftar-hadir-manual-ruang-1-sesi-1.pdf", pdf.suggested_filename
    with Path(pdf.path()).open("rb") as data:
        assert data.read(5) == b"%PDF-"
    print("Admin downloaded the attendance PDF for manual signatures.")

    teacher.goto("/teacher?tab=mengajar")
    teacher.get_by_role("button", name="Adakan ulangan", exact=True).click()
    form = teacher.get_by_role("dialog", name="Adakan ulangan")
    form.get_by_label("Nama ulangan").fill("Ulangan Bab 1")
    form.get_by_role("checkbox", name="XII-LT").check()
    form.get_by_role("button", name="Mulai ulangan").click()
    teacher.get_by_role("heading", name="Ulangan Bab 1", exact=True).wait_for()
    teacher.get_by_role("button", name="Ubah", exact=True).click()
    form = teacher.get_by_role("dialog", name="Ubah nama dan KKM")
    form.get_by_label("Nama ulangan").fill("Ulangan Bab 2")
    form.get_by_role("button", name="Simpan", exact=True).click()
    teacher.get_by_role("heading", name="Ulangan Bab 2", exact=True).wait_for()
    token = teacher.locator(".token-card .code").inner_text()
    student = login(browser, "/student/login", "LT0001", "siswa123", token)
    student.get_by_text("Pada kali ke-3, ujian dikunci").wait_for()
    student.get_by_role("button", name="Mulai ujian").click()
    student.get_by_text("Jakarta", exact=True).click()
    for key in ("ArrowDown", "ArrowUp", "ArrowRight", "a", "b", " "):
        student.keyboard.press(key)
    expect(student.get_by_role("radio", name=re.compile("Jakarta"))).to_be_checked()
    student.set_viewport_size({"width": 360, "height": 660})
    student.locator(".pita").wait_for()
    top = student.locator(".opt").first.bounding_box()["y"]
    student.context.set_offline(True)
    student.get_by_text("Sambungan terputus").wait_for()
    assert student.locator(".opt").first.bounding_box()["y"] == top, "A message moved the options"
    student.context.set_offline(False)
    student.set_viewport_size({"width": 1280, "height": 720})
    print("Keys and messages left the answer of the student alone.")
    student.get_by_role("button", name="Selesai").click()
    student.get_by_role("dialog").get_by_role("button", name="Kumpulkan").click()
    student.get_by_role("dialog").get_by_text("Kode tanda terima:").wait_for(state="attached")
    teacher.get_by_role("button", name="Akhiri", exact=True).click()
    teacher.get_by_role("button", name="Akhiri ulangan").click()
    score = teacher.get_by_role("row").filter(has_text="Peserta 0001")
    expect(score.locator(".final")).to_have_text("100,0", timeout=12000)
    print("Teacher held a quiz without the admin and saw the grade.")

    teacher.goto("/teacher?tab=mengajar")
    teacher.locator("li .actions").first.get_by_role("button").last.click()
    teacher.get_by_role("menuitem", name="Salin soal", exact=True).click()
    form = teacher.get_by_role("dialog", name="Salin soal")
    copied = form.get_by_label("Nama salinan").input_value()
    form.get_by_role("checkbox", name="XII-LT").check()
    form.get_by_role("button", name="Salin soal", exact=True).click()
    teacher.get_by_text(copied, exact=False).first.wait_for()
    print("Teacher copied the questions.")

    teacher.goto("/teacher?tab=mengajar")
    teacher.get_by_role("button", name="Unggah soal", exact=True).first.click()
    form = teacher.get_by_role("dialog", name="Unggah soal")
    form.get_by_role("checkbox", name="XII-LT").check()
    form.get_by_label("Nama soal (opsional)").fill("Soal Crafter")
    form.locator("input[type=file]").set_input_files(CRAFTER_ZIP)
    form.get_by_role("button", name="Unggah soal", exact=True).click()
    teacher.get_by_role("heading", name="Soal siap dipakai").wait_for()
    teacher.get_by_role("dialog").get_by_role("button", name="Tutup", exact=True).last.click()
    row = teacher.get_by_role("listitem").filter(has_text="Soal Crafter")
    row.get_by_role("button", name="Adakan ulangan", exact=True).click()
    form = teacher.get_by_role("dialog", name="Adakan ulangan")
    form.get_by_role("checkbox", name="XII-LT").check()
    form.get_by_role("button", name="Mulai ulangan").click()
    token = teacher.locator(".token-card .code").inner_text()
    student = login(browser, "/student/login", "LT0001", "siswa123", token)
    student.set_viewport_size({"width": 1280, "height": 800})
    student.get_by_role("button", name="Mulai ujian").click()
    student.locator(".sheet").wait_for()
    cells = student.locator(".side .cell")
    for i in range(cells.count()):
        cells.nth(i).click()
        wide = student.evaluate("document.documentElement.scrollWidth - innerWidth")
        assert wide <= 0, f"Question {i + 1} is wider than the screen"
    cells.nth(1).click()
    student.get_by_text("Oksigen, di kloroplas").click()
    cells.nth(3).click()
    for text in ("Nilai Januari 2024 negatif", "Nilai Juni tetap"):
        student.get_by_text(text).click()
    cells.nth(5).click()
    student.get_by_label("Jawaban angka").fill("4,5")
    student.get_by_placeholder("Tulis satuan").fill("km/jam")
    student.reload()
    cells.nth(5).click()
    expect(student.get_by_placeholder("Tulis satuan")).to_have_value("km/jam")
    student.get_by_role("button", name="Kumpulkan", exact=True).click()
    student.get_by_role("dialog").get_by_role("button", name="Kumpulkan").click()
    student.get_by_role("dialog").get_by_text("Kode tanda terima:").wait_for(state="attached")
    # Two right answers of 6 points and two of the three right picks of a third one.
    deadline = time.monotonic() + 10
    while db.execute("SELECT score_source, skor FROM hasil_tes ORDER BY id DESC LIMIT 1").fetchone() != CRAFTER_SCORE:
        assert time.monotonic() < deadline, db.execute("SELECT status, score_source, skor FROM hasil_tes ORDER BY id DESC LIMIT 1").fetchone()
        time.sleep(0.1)
    teacher.get_by_role("button", name="Akhiri", exact=True).click()
    teacher.get_by_role("button", name="Akhiri ulangan").click()
    print("Teacher uploaded a quiz from Quiz Crafter; its answers were kept and graded.")

    teacher.goto("/teacher?tab=mengajar")
    row.get_by_role("button", name="Adakan ulangan", exact=True).click()
    form = teacher.get_by_role("dialog", name="Adakan ulangan")
    form.get_by_role("radio", name="Quiz Crafter").click()
    form.get_by_role("button", name="Lihat contoh").click()
    teacher.locator(".player .cover .go").wait_for()
    teacher.keyboard.press("Escape")
    expect(teacher.locator(".player")).to_have_count(0)
    form.get_by_role("button", name="Mulai ulangan").click()
    token = teacher.locator(".token-card .code").inner_text()
    student = login(browser, "/student/login", "LT0001", "siswa123", token)
    student.set_viewport_size({"width": 1280, "height": 800})
    student.get_by_role("button", name="Mulai ujian").click()
    question, onward = student.locator(".player main"), student.locator(".player footer .go")
    student.locator(".player .cover .go").click()
    student.locator(".player .card .go").click()
    doubt = student.locator(".player").get_by_role("button", name="Ragu-ragu", exact=True)
    doubt.click()
    expect(doubt).to_have_attribute("aria-pressed", "true")
    student.reload()
    expect(doubt).to_have_attribute("aria-pressed", "true")
    question.get_by_text("Oksigen, di kloroplas").click()
    onward.click()
    question.get_by_text("Salah", exact=True).wait_for()
    onward.click()
    for text in ("Nilai Januari 2024 negatif", "Nilai Juni tetap"):
        question.get_by_text(text).click()
    onward.click()
    question.locator("input").first.wait_for()
    onward.click()
    question.locator("input").nth(1).fill("km/jam")
    question.locator("input").nth(0).fill("4,5")
    student.reload()
    expect(question.locator("input").nth(1)).to_have_value("km/jam")
    for _ in range(40):  # Moving through the page is not leaving it.
        student.keyboard.press("Tab")
    for _ in range(20):
        if "Kumpulkan" in onward.inner_text():
            break
        wide = student.evaluate("document.documentElement.scrollWidth - innerWidth")
        assert wide <= 0, "A question on the screen of Quiz Crafter is too wide"
        onward.click()
    left = db.execute("SELECT exit_total FROM cek_login ORDER BY id DESC LIMIT 1").fetchone()[0]
    assert left == 0, f"{left} leaves recorded"
    last = db.execute("SELECT max(id) FROM hasil_tes").fetchone()[0]
    onward.click()
    student.get_by_role("button", name="Kumpulkan").last.click()
    student.get_by_role("dialog").get_by_text("Kode tanda terima:").wait_for(state="attached")
    deadline = time.monotonic() + 10
    while db.execute("SELECT score_source, skor FROM hasil_tes WHERE id>?", (last,)).fetchone() != CRAFTER_SCORE:
        assert time.monotonic() < deadline, db.execute("SELECT status, score_source, skor FROM hasil_tes WHERE id>?", (last,)).fetchone()
        time.sleep(0.1)
    teacher.get_by_role("button", name="Akhiri", exact=True).click()
    teacher.get_by_role("button", name="Akhiri ulangan").click()
    print("The same quiz on the screen of Quiz Crafter gave the same score.")

    admin.goto("/admin/tryouts/form")
    admin.get_by_label("Nama tryout").fill("Tryout 1")
    admin.get_by_role("checkbox", name="XII-LT").check()
    admin.get_by_label("Mapel", exact=True).click()
    admin.get_by_role("option").first.click()
    admin.get_by_label("Soal", exact=True).click()
    admin.get_by_role("option", disabled=False).filter(has_not_text="Crafter").first.click()
    start = datetime.now(timezone(timedelta(hours=7))) - timedelta(minutes=1)  # the seeded school is in WIB
    admin.get_by_label("Mulai (WIB)").fill(start.strftime("%Y-%m-%dT%H:%M"))
    admin.get_by_role("button", name="Buat tryout", exact=True).click()
    admin.get_by_role("heading", name="Tryout 1", exact=True).wait_for()
    token = admin.locator(".token-card .code").inner_text()
    student = login(browser, "/student/login", "LT0001", "siswa123", token)
    student.get_by_text("Tryout 1", exact=True).first.wait_for()
    student.get_by_role("button", name="Mulai ujian").click()
    student.get_by_text("Jakarta", exact=True).click()
    student.get_by_role("button", name="Selesai").click()
    student.get_by_role("dialog").get_by_role("button", name="Kumpulkan").click()
    student.get_by_role("dialog").get_by_text("Kode tanda terima:").wait_for(state="attached")
    score = admin.get_by_role("row").filter(has_text="Peserta 0001")
    expect(score.get_by_role("cell").nth(1)).to_have_text("100,0", timeout=20000)
    print("Admin held a tryout and saw the average.")

    admin.goto("/admin/tryouts/form")
    admin.get_by_role("radio", name="Berurutan (UTBK)").click()
    expect(admin.get_by_label("Lama (menit)")).to_have_count(7)
    expect(admin.get_by_label("Bagian 5", exact=True)).to_contain_text("Literasi Ilmu Pengetahuan")
    print("A tryout in the form of the UTBK starts with its seven sections.")

    results = login(browser, "/student/results", "LT0001", "siswa123")
    results.get_by_role("heading", name="Belum ada hasil yang ditampilkan").wait_for()
    print("Student signed in without a token, and sees no results before the committee shows them.")


if __name__ == "__main__":
    base, database = sys.argv[1:]
    page_errors = []
    if not re.fullmatch(r"https://127\.0\.0\.1:[0-9]+", base):
        raise ValueError("Only a local TestBrowserSmoke server is allowed")
    with sync_playwright() as p, sqlite3.connect(Path(database).as_uri() + "?mode=ro", uri=True) as db:
        browser = p.chromium.launch(executable_path=os.environ["AETHER_TEST_CHROME"])
        try:
            smoke(browser, db)
            if page_errors:
                raise AssertionError(page_errors)
        finally:
            browser.close()
