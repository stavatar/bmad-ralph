# Suggested Commands for Development

## Essential
| Command | Description |
|---------|-------------|
| `C:/Go/bin/go.exe test ./...` | Run all tests |
| `C:/Go/bin/go.exe build -o ralph ./cmd/ralph` | Build binary |
| `C:/Go/bin/go.exe fmt ./...` | Format all Go files |
| `C:/Go/bin/go.exe mod tidy` | Clean up go.mod/go.sum |
| `make build` | Build via Makefile |

## Testing (specific)
| Command | Description |
|---------|-------------|
| `C:/Go/bin/go.exe test ./plan/...` | Test plan package |
| `C:/Go/bin/go.exe test ./runner/...` | Test runner package |
| `C:/Go/bin/go.exe test ./config/...` | Test config package |
| `C:/Go/bin/go.exe test ./cmd/ralph/...` | Test CLI package |
| `C:/Go/bin/go.exe test -v ./plan/... -run TestName` | Run specific test |
| `C:/Go/bin/go.exe test ./plan/ -update` | Update golden files |
| `C:/Go/bin/go.exe test -cover ./...` | Coverage report |

## Git
| Command | Description |
|---------|-------------|
| `git status` | Working tree status |
| `git diff` | Unstaged changes |
| `git log --oneline -20` | Recent commits |
| `git check-ignore -v <path>` | Verify gitignore rules |

## System Utils (Windows/WSL)
| Command | Description |
|---------|-------------|
| `ls` | List files (bash on Windows) |
| `file <filename>` | Check line endings (CRLF vs LF) |
| `find . -name "*.go"` | Find Go files |
| `grep -r "pattern" --include="*.go"` | Search in Go files |

## Ralph CLI (when built)
| Command | Description |
|---------|-------------|
| `ralph run` | Execute story development loop |
| `ralph plan --input docs/prd.md <project-dir>` | Generate plan |
| `ralph plan --interleaved --input docs/prd.md <dir>` | Interleaved plan+execute |
| `ralph distill` | Manual knowledge distillation |
| `ralph init` | Initialize project config |
| `ralph replan` | Regenerate plan |
