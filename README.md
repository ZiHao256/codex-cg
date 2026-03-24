# codex-cg

`codex-cg` is a wrapper around the stock Codex CLI that adds a message picker and local-anchor-first jump flow without patching Codex itself.

The main use case is fast transcript navigation in long Codex sessions:

- keep the stock Codex TUI
- press `Ctrl+G` to open a message overlay
- filter messages with `/keyword`
- move with `j` / `k` or arrow keys
- press `Enter` to jump to the selected message

## What It Does

`codex-cg` starts the normal `codex` process, tracks the active session transcript, opens a picker overlay, resolves the selected message into a strong local target, then drives the transcript view with bounded retries and viewport verification.

It is designed to improve message navigation, not to replace or fork the upstream Codex interface.

## Features

- Wrapper overlay on top of the stock Codex TUI
- `Ctrl+G` message picker
- In-overlay search with `/`
- `j` / `k` and arrow-key navigation
- Local-anchor-first jump strategy
- Explicit jump failure reasons instead of silent misses
- No Codex source patching required

## Requirements

- Go `1.24+` if building from source
- A working `codex` binary available on `PATH`
- Access to the same Codex session files used by the wrapper
- A transcript profile compatible with the current implementation

## Installation

### Install with Go

```bash
go install github.com/ZiHao256/codex-cg/cmd/cg@latest
```

### Build from Source

```bash
git clone git@github.com:ZiHao256/codex-cg.git
cd codex-cg
go build -o ./bin/cg ./cmd/cg
```

## Quick Start

Start Codex through the wrapper instead of invoking `codex` directly:

```bash
cg resume --last --no-alt-screen
```

Inside the running session:

1. Press `Ctrl+G`
2. Type `/keyword` to filter if needed
3. Move with `j` / `k` or the arrow keys
4. Press `Enter` to jump

## Failure Reasons

When a jump cannot complete, the wrapper reports an explicit reason.

- `ambiguous_match`: there is evidence for one or more candidate regions, but uniqueness was not established
- `time_budget_exceeded`: the jump deadline elapsed before a verified landing was found
- `anchor_not_found`: both search sides exhausted with only absent evidence
- `profile_mismatch`: the screen no longer matches the expected transcript profile
- `viewport_unstable`: the transcript view did not stabilize as required
- `session_not_bound`: the wrapper could not resolve the active Codex session

## Usage Notes

- The tool is intended to preserve the stock Codex interaction model.
- The wrapper depends on transcript parsing and screen-profile matching, so profile changes upstream may require updates here.
- The current implementation targets the existing Codex transcript profile in this repository and should be treated as profile-sensitive.

## Development

### Run Tests

```bash
go test ./internal/jump -v
go test ./internal/app -v
```

### Main Packages

- `cmd/cg`: CLI entrypoint
- `internal/app`: wrapper runtime and input/output coordination
- `internal/jump`: target resolution, viewport verification, jump state machine
- `internal/overlay`: message picker UI
- `internal/session`: transcript indexing and session binding
- `internal/profile`: transcript screen-profile matching

## Roadmap

- Improve profile portability
- Add release binaries
- Harden busy-state detection
- Expand end-to-end tests for more terminal behaviors

## License

MIT
