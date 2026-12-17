"""Driven by TestBrowserSmoke, against its disposable local school only."""

import csv
import os
import re
import sqlite3
import sys
import time
from pathlib import Path

from playwright.sync_api import expect, sync_playwright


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
    row = admin.get_by_role("row").filter(has_text="Gelombang LT")
    row.get_by_role("button", name="Aktifkan", exact=True).click()
    row.get_by_text("Aktif", exact=True).wait_for()
    print("Admin activated scheduled wave.")
    teacher = login(browser, "/teacher/login", "lt-teacher-1", "siswa123")
    teacher.get_by_role("button", name="Buka ruang", exact=True).click()
    teacher.get_by_text("Peserta 0001", exact=True).first.wait_for()
    print("Teacher opened assigned room.")
    student = login(browser, "/student/login", "LT0001", "siswa123", "LAN357")
    student.get_by_role("button", name="Mulai ujian").click()
    frame = student.frame_locator("#exam-iframe")
    frame.get_by_role("button", name="Kirim jawaban contoh").click()
    dialog = student.get_by_role("dialog")
    dialog.get_by_text("Kode tanda terima:", exact=False).wait_for()
    receipt = dialog.locator("p span").last.inner_text().strip()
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

    row.get_by_role("button", name="Ubah", exact=True).click()
    admin.get_by_label("Status gelombang").click()
    admin.get_by_role("option", name="Selesai", exact=True).click()
    admin.get_by_role("button", name="Simpan perubahan").click()
    row.get_by_text("Selesai", exact=True).wait_for()
    print("Admin closed the wave.")

    admin.get_by_role("link", name="Hasil ujian", exact=True).click()
    result = admin.get_by_role("row").filter(has_text="Peserta 0001")
    expect(result.locator('[data-label="Skor"]')).to_have_text(re.compile(r"^\s*10\.0\s*/\s*10\.0\s*$"), timeout=12000)
    admin.get_by_text("Unduh rekap nilai atau jawaban esai", exact=True).click()
    admin.get_by_role("radiogroup", name="Format unduhan rekap nilai").get_by_role("radio", name="CSV").click()
    with admin.expect_download() as report:
        admin.get_by_role("button", name="Rekap nilai", exact=True).click()
    download = report.value
    assert download.suggested_filename == "rekap_hasil_ujian.csv", download.suggested_filename
    with Path(download.path()).open(encoding="utf-8-sig", newline="") as data:
        entries = list(csv.DictReader(data))
    assert len(entries) == 1, "Expected only the synthetic participant in the recap"
    row = entries[0]
    assert row["NO_ID"] == "LT0001" and row["NAMA_PESERTA"] == "Peserta 0001", "Wrong participant in recap"
    assert row["GELOMBANG"] == "Gelombang LT", "Wrong wave in recap"
    assert row["SKOR"] == row["SKOR_MAKSIMAL"] == "10.00", "CSV grade differs from Results or the stored grade"
    print("Admin saw the final grade and downloaded the result recap.")

    admin.get_by_role("link", name="Dokumen ujian", exact=True).click()
    admin.get_by_role("heading", name="Dokumen ujian", exact=True).wait_for()
    admin.get_by_role("heading", name="Ruang 1 · Ujian LAN Readiness", exact=True).wait_for()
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
