# Build, Test & CI Commands

## Build
```bash
# Build binary (from project root)
C:/Go/bin/go.exe build -o ralph ./cmd/ralph
# or via Makefile
make build
```

## Test
```bash
# Run all tests
C:/Go/bin/go.exe test ./...

# Run specific package tests
C:/Go/bin/go.exe test ./plan/...
C:/Go/bin/go.exe test ./runner/...
C:/Go/bin/go.exe test ./config/...
C:/Go/bin/go.exe test ./cmd/ralph/...

# Update golden files
C:/Go/bin/go.exe test ./plan/ -update
C:/Go/bin/go.exe test ./runner/ -update

# Run with verbose output
C:/Go/bin/go.exe test -v ./plan/... -run TestSpecificName

# Coverage
C:/Go/bin/go.exe test -cover ./...
```

## Lint
```bash
# golangci-lint v2 (7 linters) — only in CI, not installed locally on WSL
# CI runs: golangci-lint run
```

## Format
```bash
C:/Go/bin/go.exe fmt ./...
```

## Tidy
```bash
C:/Go/bin/go.exe mod tidy
```

## CI Pipeline
- GitHub Actions, Go 1.25 matrix
- golangci-lint v2 (7 linters)
- goreleaser v2: linux/darwin, amd64/arm64, CGO_ENABLED=0

## Platform Notes
- Go binary: `C:\Go\bin\go.exe` (Windows native, not WSL)
- CRLF auto-fixed by PostToolUse hook (`.claude/hooks/fix-crlf.sh`)
- gopls NOT installed locally — Serena LSP features unavailable
