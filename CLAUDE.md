# Skillpath: instructions for coding agents

Skillpath is a local Go service that turns a developer's skills and a goal into a learning path, and answers one question well: "what should I do in my next 20 minutes?". It is a hackathon entry. The brief is in `docs/challenge-brief.md`; read it before changing scope.

## Commands

- Build: `go build ./...`
- Test: `go test ./...`
- Vet: `go vet ./...`
- Format: `gofmt -l .` must print nothing.
- Run: `go run ./cmd/skillpath` and open http://127.0.0.1:8080

Run build, vet, format and tests before every commit. Do not commit with a failing test.

## Layout

| Package | Owns |
|---|---|
| `cmd/skillpath` | Flags, wiring, HTTP server lifecycle. |
| `internal/learning` | Catalog, goals, assessments, exercises, gap and plan calculation. Pure Go, no I/O. |
| `internal/advisor` | The agent feature: request, proposal, validation, fallback, failure classes. |
| `internal/claudecli` | Running the `claude` CLI: process lifetime, envelope decoding, error kinds. |
| `internal/store` | SQLite persistence, transactions, revisions. |
| `internal/web` | Handlers, form decoding, embedded templates. |

## Go rules

- Standard library first. A new dependency needs a decision entry in the work log.
- The module targets Go 1.27. Use a generic method only where a method's result type is chosen by its caller, as in `Store.inTx`. Do not add type parameters that have one instantiation.
- Define interfaces where they are consumed, and only when there are two real implementations (for example the advisor and its test double). No repository interfaces, no dependency-injection container.
- `context.Context` is the first parameter of anything that does I/O. Never store it in a struct. Never call `context.Background()` inside a request path.
- Wrap errors with `%w` and context about the operation. Compare with `errors.Is` and `errors.As`. Never discard an error silently.
- Anything the user sees in a list must have a defined order. Never let map iteration decide it.
- No transaction stays open across a model call.
- Bound everything that comes from outside: request bodies, subprocess output, model text.
- Tests are table-driven where there are several cases, use `t.TempDir()` for files, and use the real SQLite store instead of mocks.

## Domain rules

- `skills.json` is the organisers' skill graph. Its parent links are for browsing only. They never create prerequisites, credit or time discounts.
- Prerequisites exist between exercises and are authored in the recipe files.
- The model may only choose among steps the server offers. The server validates every model answer before showing it, and a learner must apply it explicitly.
- Every model failure must still leave the learner with an exercise they can do.

## Work log and commits

- Decisions live in `.worklog/README.md` with IDs `D1`, `D2`, and so on.
- Add the log entry in the same commit as the first code that carries the decision out, or earlier.
- Every commit that carries a decision out has a `Decision: Dn` trailer, one line per decision.
- Never squash, rebase, amend pushed commits or force-push.
- No names, emails, tokens, absolute paths or account IDs in the repo, the logs or the test fixtures.
