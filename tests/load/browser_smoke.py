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


def login(browser, path, username, password, token=None, dark=False, phone=False):
    ctx = browser.new_context(base_url=base, ignore_https_errors=True, service_workers="block", timezone_id="Asia/Jakarta",
                              color_scheme="dark" if dark else "light", device_scale_factor=2,
                              viewport={"width": 390, "height": 844} if phone else {"width": 1280, "height": 800})
    page = ctx.new_page()
    page.set_default_timeout(10000)
    page.on("pageerror", lambda err: page_errors.append(err))
    page.goto(path)
    form = page.locator("form:visible").first
    form.locator("input:visible").first.fill(username)
    form.locator("input[type=password]").fill(password)
    if token:
        form.get_by_label("Token ujian").fill(token)
    form.locator("button[type=submit]").click()
    page.wait_for_timeout(1500)
    return page


def shot(page, name):
    page.wait_for_timeout(700)
    page.screenshot(path=os.path.join(os.environ["FOTO"], name + ".png"))
    print("foto", name)


def attempt(name, fn):
    try:
        fn()
    except Exception as e:
        print("GAGAL", name, str(e)[:600])


def smoke(browser, db):
    admin = login(browser, "/admin", "ltadmin", "adminpass123")
    dark = login(browser, "/admin", "ltadmin", "adminpass123", dark=True)

    def sessions():
        admin.goto("/admin/exam-sessions")
        row = admin.get_by_role("listitem").filter(has_text="Gelombang LT")
        row.get_by_role("button", name="Aktifkan", exact=True).click()
        row.get_by_role("button", name="Salin token").wait_for()
        admin.wait_for_timeout(5000)
        row.locator(".more button").click()
        shot(admin, "admin-jadwal-menu")
    attempt("sessions", sessions)

    students = []
    def exam():
        for n, phone in ((1, False), (2, True), (3, True), (4, True), (5, True)):
            s = login(browser, "/student/login", f"LT000{n}", "siswa123", "LAN357", phone=phone)
            s.get_by_role("button", name="Mulai ujian").click()
            s.get_by_text("Jakarta", exact=True).click()
            students.append(s)
        students[1].get_by_role("button", name="Ragu-ragu").click()
        shot(students[0], "siswa-komputer")
        shot(students[1], "siswa-hp")
    attempt("exam", exam)

    def dashboard():
        admin.goto("/admin"); admin.wait_for_timeout(1500); shot(admin, "admin-beranda")
        dark.goto("/admin"); dark.wait_for_timeout(1500); shot(dark, "admin-beranda-gelap")
    attempt("dashboard", dashboard)

    teacher = login(browser, "/teacher/login", "lt-teacher-1", "siswa123")
    def room():
        shot(teacher, "guru-mengawas")
        teacher.get_by_role("button", name="Buka ruang", exact=True).click()
        teacher.get_by_text("Peserta 0002", exact=True).first.click()
        teacher.get_by_role("button", name="Pindah perangkat").wait_for()
        shot(teacher, "guru-tindakan-siswa")
    attempt("room", room)

    def teaching():
        teacher.goto("/teacher?tab=mengajar")
        teacher.locator("li .actions").first.get_by_role("button").last.click()
        shot(teacher, "guru-mengajar-menu")
        teacher.keyboard.press("Escape")
        teacher.goto("/teacher?tab=ulangan"); teacher.wait_for_timeout(1000)
        shot(teacher, "guru-ulangan-kosong")
        phone = login(browser, "/teacher/login", "lt-teacher-1", "siswa123", phone=True)
        phone.goto("/teacher?tab=mengajar"); phone.wait_for_timeout(1000)
        shot(phone, "guru-hp")
    attempt("teaching", teaching)

    for path, name in (("/admin/documents", "admin-dokumen"), ("/admin/soal-packages", "admin-soal"), ("/admin/rooms", "admin-ruang"),
                       ("/admin/classes", "admin-kelas"), ("/admin/students", "admin-siswa"), ("/admin/tryouts", "admin-tryout-kosong"), ("/admin/results", "admin-nilai")):
        def view(path=path, name=name):
            admin.goto(path); admin.wait_for_timeout(1300)
            if name in ("admin-soal", "admin-siswa"):
                admin.get_by_role("button", name=re.compile("^Tindakan untuk")).first.click()
            shot(admin, name)
        attempt(name, view)

    def tryout():
        admin.goto("/admin/tryouts/form")
        admin.get_by_label("Nama tryout").fill("Tryout 1")
        admin.get_by_role("checkbox", name="XII-LT").check()
        admin.get_by_label("Mapel", exact=True).click()
        admin.get_by_role("option").first.click()
        admin.get_by_label("Soal", exact=True).click()
        admin.get_by_role("option", disabled=False).first.click()
        start = datetime.now(timezone(timedelta(hours=7))) - timedelta(minutes=1)
        admin.get_by_label("Mulai (WIB)").fill(start.strftime("%Y-%m-%dT%H:%M"))
        admin.get_by_role("button", name="Buat tryout", exact=True).click()
        admin.get_by_role("heading", name="Tryout 1", exact=True).wait_for()
        admin.wait_for_timeout(5000)
        shot(admin, "admin-tryout")
        dark.goto(admin.url); dark.wait_for_timeout(1500); shot(dark, "admin-tryout-gelap")
    attempt("tryout", tryout)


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
