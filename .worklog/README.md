# Work log

The decisions that shaped this solution, and why. Each decision has an ID, and every commit that carries it out has a `Decision: Dn` trailer.

Check the links:

```
git log --grep="Decision: D2" --oneline
git log --oneline -- .worklog/README.md
```

## About the build

| | |
|---|---|
| Stack you built in | Go |
| Interface (API, CLI, UI, other) | Server-rendered web UI |
| Coding agent(s) and model(s) | Claude Code (Claude Fable 5.2); Codex CLI (gpt-6.2-astra) as a read-only design reviewer |
| LLM used in the agent feature | Claude Haiku through the local `claude` CLI |
| Extensions built, if any | None yet |

## Decisions

### D1. One Go binary with a server-rendered UI

- **When:** day 1
- **Area:** architecture, interface
- **Context:** the brief allows an API, a CLI or a UI. Judges watch a three-minute screen recording and then read the code for idiomatic Go.
- **Options considered:** a JSON API with a separate JavaScript front end; a CLI; one binary that renders HTML with `net/http` and `html/template`.
- **Choice:** one binary, standard-library routing and templates, embedded assets, no front-end build.
- **Why:** a UI shows five capabilities faster on video than a terminal. A second API surface would double the error contracts and tests without helping the demo. Trade-off: no machine-readable API.
- **Agent's role:** I asked Claude Code for a design, then had Codex review it read-only. Both agreed on this shape. Codex argued for fewer packages than the first draft (five instead of eight) and I took that.
- **Commits:**
- **Looking back:**
