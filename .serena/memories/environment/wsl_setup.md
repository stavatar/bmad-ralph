# Environment: Windows + WSL Setup

## Go Binary
- Path: `C:\Go\bin\go.exe` (Windows native)
- From WSL/bash: `C:/Go/bin/go.exe` or `/mnt/c/Go/bin/go.exe`
- go.exe cannot execute bash scripts — use self-reexec pattern for mock binaries

## Claude CLI on Windows
- `claude` CLI is `.cmd` npm shim → runs via `cmd.exe /c`
- Multi-line positional arguments get truncated to first line
- Fix: `session.go` uses `maxPromptArgLen = 0` → always delivers via stdin

## Filesystem
- Windows NTFS mounted via WSL
- Write/Edit tools create CRLF → auto-fixed by PostToolUse hook
- `.gitattributes` enforces LF on git add
- `os.MkdirAll` on nonexistent root paths succeeds on WSL
- `os.SameFile()` for path comparison (Windows 8.3 short names)

## UserHomeDir
- Windows Go: `os.UserHomeDir()` uses `USERPROFILE` not `HOME`
- Tests: `t.Setenv` both `HOME` and `USERPROFILE`
- Failure tests: also clear `HOMEDRIVE`/`HOMEPATH`

## Tools Not Available Locally
- gopls — NOT installed → Serena LSP features (get_symbols_overview, find_symbol, etc.) unavailable
- golangci-lint — only in CI
