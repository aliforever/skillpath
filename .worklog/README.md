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
- **Commits:** `d65fa72`
- **Looking back:**

### D2. Reach the model through the local `claude` CLI with a JSON schema

- **When:** day 1
- **Area:** agent feature, tooling
- **Context:** the service needs an LLM at run time, and the rules forbid secrets in the repo. I did not want an API key at all.
- **Options considered:** the Anthropic API with a key in the environment; a local model through Ollama; shelling out to the `claude` CLI in headless mode, which uses the developer's own login.
- **Choice:** the CLI, called with `--json-schema`, no tools, no MCP servers, no settings and no session persistence. The answer is read from the `structured_output` field of the result envelope.
- **Why:** no key to manage or leak, and the schema is enforced before the answer reaches Go. Trade-offs: a subprocess per call, about two to three seconds of latency, and anyone who wants live advice needs the CLI installed and signed in. The service must therefore work fully without it.
- **Agent's role:** Claude Code first proposed an API key. I asked why a key was needed and steered it to the subscription login. It then ran two spike calls: one success, and one forced failure with an unknown model. The failure taught us that the CLI exits 1 and still prints an envelope with `is_error: true` and `subtype: "success"`, so the decoder trusts `is_error` and ignores `subtype`. The sanitised envelopes are the test fixtures.
- **Commits:** `e337ee0`
- **Looking back:**

### D3. The skill graph is for browsing; prerequisites are authored between exercises

- **When:** day 1
- **Area:** data, domain model
- **Context:** `skills.json` has 100 nodes with only a name and a parent. The gap analysis must start from it, and a path needs an order.
- **Options considered:** treat a parent as a prerequisite of its children; ask the model to invent prerequisites at run time; use the graph only to name, browse and match skills, and write prerequisites by hand between concrete exercises.
- **Choice:** the third. Parent links feed breadcrumbs only. Free-text goals are matched against whole skill names and a short alias list, and the result is a suggestion the learner confirms.
- **Why:** the graph files Kotlin under Android and RabbitMQ under DevOps, so parent-as-prerequisite would tell a backend developer to learn Android first. Model-invented prerequisites would make the order depend on a call that can fail. Trade-off: hand-written exercises cover few skills; the rest get a generic exercise.
- **Agent's role:** Claude Code's first draft used parents as prerequisites. Codex's review pointed at the Kotlin and RabbitMQ edges and I overruled the draft. Writing the matcher test also exposed that "Design a REST API" matched the Design skill, so that one name is excluded from matching.
- **Commits:**
- **Looking back:**
