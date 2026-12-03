.PHONY: run seed build release build-desktop test clean help

# Legacy Make targets (npm run dev is recommended)
run:
	go run ./cmd/server

seed:
	go run ./cmd/seed

build:
	go build -o bin/aether-cbt ./cmd/server

release:
	go run scripts/release.go

build-desktop:
	go run scripts/build-desktop.go

test:
	go vet ./cmd/... ./internal/...
	go test -count=1 ./cmd/... ./internal/...

clean:
	rm -rf bin/ release/

help:
	@echo "Aether CBT - Available commands:"
	@echo ""
	@echo "  npm run dev              → Start BOTH backend + frontend (recommended)"
	@echo "  npm run dev:backend-only → Start only Go backend"
	@echo "  npm run dev:frontend-only→ Start only SvelteKit frontend"
	@echo "  npm run seed             → Seed sample data"
	@echo "  npm run release          → Build single-binary embedded releases"
	@echo "  npm run build:desktop    → Build Desktop Proctor Panel (Wails v2)"
	@echo ""
	@echo "  make run                 → Start backend only (alternative)"
	@echo "  make seed                → Seed sample data"
	@echo "  make test                → Run Go vet + tests"
	@echo "  make clean               → Remove bin/ and release/ artifacts"
