# Aether CBT — Agent Operating Guide (`AGENTS.md`)

This repository contains **Aether CBT**, a cross-platform Computer-Based Testing platform built with:
- **Backend & Ops**: Go + Fiber v2 + pure-Go SQLite 3 (`modernc.org/sqlite`, WAL mode, `CGO_ENABLED=0` compatible).
- **Web Frontend (`web/`)**: SvelteKit 3 + Svelte 5 (Runes) + TypeScript 6 (`strict: true`) + Tailwind CSS v4 + static inline SVG (offline login illustration).
- **Desktop Proctor Control Panel**: Wails v2 (Go + Svelte) targeting **Windows 10/11** and **Linux**.

---

## 1. Mandatory Skill-First Protocol

**Before designing, writing, editing, refactoring, debugging, or reviewing ANY code**, you MUST inspect the routing table below and **read the relevant `SKILL.md` file(s)** from `~/.gemini/config/skills/` first. Never guess conventions when a matching skill exists.

| Task Domain / File Scope | Global Skill(s) to Read First | Exact Path |
| :--- | :--- | :--- |
| **UI/UX design, layout, color, typography, Light/Dark mode, SVG illustrations, polish** | `gemini-frontend-design` | `~/.gemini/config/skills/gemini-frontend-design/SKILL.md` |
| **UI craft: layout, copy, states (`impeccable`), interaction and motion detail (`emil-design-eng`, `animate`, `review-animations`, `break-ui`, `mobile-native`), when installed in this project** | `impeccable`, `emil-design-eng` | `.claude/skills/impeccable/SKILL.md`<br>`.claude/skills/emil-design-eng/SKILL.md` |
| **Svelte 5 components (`.svelte`), runes (`$state`, `$derived`, `$effect`, `$props`), snippets, SvelteKit routes** | `svelte5-best-practices` | `~/.gemini/config/skills/svelte5-best-practices/SKILL.md` |
| **TypeScript types, strict mode, generics, API contracts (`web/src/lib/types/`)** | `typescript-strict`, `typescript-advanced-types` | `~/.gemini/config/skills/typescript-strict/SKILL.md`<br>`~/.gemini/config/skills/typescript-advanced-types/SKILL.md` |
| **Go code style, idioms, structuring (`cmd/`, `internal/`)** | `golang-code-style` | `~/.gemini/config/skills/golang-code-style/SKILL.md` |
| **Go error wrapping, sentinel errors, logging** | `golang-error-handling` | `~/.gemini/config/skills/golang-error-handling/SKILL.md` |
| **Go goroutines, mutexes, lifecycle, server start/stop, log streaming** | `golang-concurrency` | `~/.gemini/config/skills/golang-concurrency/SKILL.md` |
| **Go security, auth/JWT, shell execution, input validation, path safety** | `golang-security` | `~/.gemini/config/skills/golang-security/SKILL.md` |
| **Go unit/integration tests (`*_test.go`)** | `golang-testing` | `~/.gemini/config/skills/golang-testing/SKILL.md` |
| **SQLite schemas, migrations (`internal/db/migrations/`), PRAGMAs, SQL queries** | `sqlite-best-practices` | `~/.gemini/config/skills/sqlite-best-practices/SKILL.md` |
| **Desktop Proctor Control Panel (Wails v2, Windows 10/11 & Linux OS networking, firewall, static IP, autostart, builds)** | `wails-desktop-go` | `~/.gemini/config/skills/wails-desktop-go/SKILL.md` |

> **Multi-domain tasks**: If a task spans multiple layers (for example, a Wails desktop panel with a Go networking backend and Svelte 5 UI), read **every** matching skill before making edits.

---

## 2. Project Invariants & Hard Rules

### Frontend (`web/`)
- **Strict TypeScript**: Keep `"strict": true`, `"noUncheckedIndexedAccess": true`, and `"noImplicitOverride": true`. Zero `any`, zero `@ts-ignore`.
- **Subpath Imports**: `web/package.json` maps `#lib/*` to `./src/lib/*`. Import `.ts` and `.svelte.ts` modules with `.js` extensions (keep `.svelte` components as `.svelte`).
- **Svelte 5 Module Exports**: Put any `export type` or `export interface` inside `<script module lang="ts">`, never `<script lang="ts">`.
- **Tailwind CSS v4 Class Rule**: Never mix `text-[var(--text-body)]` / `text-[var(--text-sm)]` with `text-[var(--...)]` color utilities (Tailwind v4 resolves `text-[var(...)]` as color). Always use `.t-body`, `.t-sm`, `.t-dense`, and `.t-section` from `web/src/app.css` for typography sizing.
- **Design System & Consistency**:
  - Support **Light Mode**, **Dark Mode**, and **System** cleanly across every view (including forced Light Mode in `@media print`).
  - Use our custom portal-rendered `Select.svelte` for all dropdowns — never introduce raw native `<select>` / `<option>` elements.
  - Follow [`DESIGN.md`](DESIGN.md) for color roles, type scale, shape, motion, and vocabulary. It is the single source of truth for the UI.
  - One bundled offline font family (`Atkinson Hyperlegible Next` with `tabular-nums`, no `font-mono`), sentence case UI labels, and generous whitespace without jargon or clutter.

### Backend & Exam Domain (`cmd/`, `internal/`, `desktop/`)
- **Pure-Go Cross-OS Compatibility**: Never introduce CGO-only Go dependencies in core server packages or Windows desktop targets so `GOOS=windows GOARCH=amd64 CGO_ENABLED=0` remains cleanly cross-compilable from Linux.
- **Exam Tokens & Portal Switch**:
  - `exam_session.token` is the **single source of truth** for student exam login and session entry (no `settings.token` fallback).
  - Human-entered exam tokens must be **6–7 characters**, configurable across `mixed`, `letters`, and `digits`, and must strictly exclude ambiguous characters **`O`, `0`, `I`, `1`**.
  - `settings.is_exam_active` controls whether new student logins are accepted without kicking active examinees.
- **Cross-OS Filesystem & OS Commands**:
  - Always use `filepath.Join` and `os.MkdirAll` for data/queue/soal directories.
  - Isolate OS-specific logic with `//go:build windows` and `//go:build linux` files; hide child console windows on Windows (`HideWindow: true`); never pass unsanitized strings to shell commands.

---

## 3. Verification Gates (Run Before Finishing)

1. **Web Frontend**: `cd web && npm run check && npm run build` (must finish with **0 errors, 0 warnings**).
2. **Backend**: `gofmt -w cmd internal desktop`, `go vet ./cmd/... ./internal/...` (avoid `go vet ./...` at repo root because of `node_modules`), and `go test -count=1 ./cmd/... ./internal/...`.
3. **Cross-OS Server Compilation**: Verify `GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build ./cmd/...`.
4. **Desktop Proctor Panel**: `cd desktop/frontend && npm run check && npm run build` and `cd desktop && go vet ./... && go test -count=1 ./... && GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build ./...`.
5. **Visual QA**: For any UI change, inspect rendered Desktop (`1440×900`) and Mobile (`390×844`) screenshots in both Light and Dark Mode to verify contrast, alignment, and zero horizontal overflow (`scrollWidth <= innerWidth`).
