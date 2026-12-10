# Skillpath

A local service that takes a developer's current skills and a goal, and returns a learning path they can work through one short session at a time. It answers one question: "what should I do in my next 20 minutes?"

**Stack built in: Go.**

Entry for the "Go beyond your stack" challenge of the Proxify Agentic Engineering hackathon. The brief is in [docs/challenge-brief.md](docs/challenge-brief.md) and the decision log is in [.worklog/README.md](.worklog/README.md).

## Run it locally

You need Go 1.27 or newer. Go 1.21 and later download it automatically unless `GOTOOLCHAIN=local` is set. No C compiler is needed.

```
go run ./cmd/skillpath
```

Open http://127.0.0.1:8080 and click **Load the demo learner**, or create your own profile.

The path, the gap analysis and progress tracking work with nothing else installed. For personal advice the service calls the `claude` command (Claude Code) with your own login. It needs no API key and stores no secret. Without the command, or with `-advisor=off`, the advisor shows the built-in exercise and says why.

| Flag | Default | Meaning |
|---|---|---|
| `-listen` | `127.0.0.1:8080` | Address the web UI listens on. |
| `-db` | `skillpath.db` | SQLite database file, created on first run. |
| `-advisor` | `claude` | `claude` asks the local CLI; `off` uses built-in exercises only. |
| `-claude-bin` | `claude` | Name or path of the claude executable. |
| `-model` | `haiku` | Model the advisor asks. |
| `-advisor-timeout` | `20s` | How long the advisor may take before the built-in exercise is shown. At most `5m`. |
| `-demo-fault` | none | Make one advisor call fail, as `call:kind`. `2:timeout` fails the second call. |

## The five capabilities

| Capability | Where |
|---|---|
| Skill profile | Card 1: skills, levels with fixed meanings, experience in your words. Card 2: the goal (a role, a project or a new stack). |
| Gap analysis | Card 3: each skill the goal needs against your level. It starts from the organisers' skill graph; add catalog skills or your own, or remove any. Exercises you are already past are listed as skipped. |
| Learning path | Card 4: ordered steps with minutes, a finish line for each step you can start, and what a waiting step waits for. |
| Progress check | Mark a step done to see the next one. "Progress and changes" lists the latest 20 changes to the path, and finished work comes back if a removed skill returns. |
| Agent feature | Card 5: say what you want from your next session. The model picks one of the ready steps and rewrites the exercise for you; nothing changes until you apply it. |

## When the model call fails

The built-in exercise is worked out before the model is asked, so every failure still leaves a step to do. The advisor names the cause: switched off, CLI not found, not signed in, busy, usage limit, timeout, unreadable answer, no answer, advice the path does not allow, or provider error. To see one on demand:

```
go run ./cmd/skillpath -demo-fault=2:timeout
```

With the CLI signed in, the first question is answered by the model. The second fails after three seconds and is labelled as simulated. Other kinds: `not_logged_in`, `rate_limited`, `unreadable`, `invalid_advice`, `no_answer`, `not_installed`, `provider_error`.

## Tests

```
go test ./...
```

Tests that call the real CLI are skipped unless `SKILLPATH_LIVE=1` is set.

Built and tested with Go 1.27.0 on Windows 11 and Claude Code 2.1.341.

## How it was built

With coding agents: Claude Code wrote the code; Codex reviewed the design and later tested the result independently (its tests are the `review_*_test.go` files). [CLAUDE.md](CLAUDE.md) holds the agent instructions, [.worklog/README.md](.worklog/README.md) the decisions, and [.worklog/sessions](.worklog/sessions) the session log with paths, emails and IDs removed.

## Layout

| Package | Owns |
|---|---|
| `cmd/skillpath` | Flags, wiring, HTTP server lifecycle. |
| `internal/learning` | Skill graph, exercises, goal templates, gap and plan calculation. No I/O. |
| `internal/advisor` | The agent feature: request, validation, fallback, failure kinds, fault injection. |
| `internal/claudecli` | Running the `claude` CLI: deadlines, bounded output, envelope decoding. |
| `internal/store` | SQLite persistence with versioned edits and revisions. |
| `internal/web` | Handlers, form decoding, templates. |
