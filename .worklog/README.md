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
- **Commits:** `cb0ef2e`
- **Looking back:**

### D4. Skip what the learner knows instead of discounting time

- **When:** day 1
- **Area:** domain model
- **Context:** the brief asks for a tool that tells you what to skip because you know it from another language, and for durations on the path.
- **Options considered:** shorten every estimate by a percentage when a related skill is known; raise the learner's level automatically when a step is ticked; give each exercise the level it reaches, skip it outright when the learner is already there, and leave levels to the learner.
- **Choice:** the third. Levels have four anchored values. An exercise at or below the assessed level is listed as skipped with the reason. Estimates are fixed per exercise and capped at 60 minutes. Skills without authored exercises get one generic exercise per missing level, with a concrete finish line.
- **Why:** a "35% faster" figure would be invented precision, and one ticked box does not prove independent ability. Trade-off: the plan cannot express "this takes you less time", only "you do not need this".
- **Agent's role:** Claude Code proposed sibling-based discounts. Codex called them invented precision and I agreed. I asked Claude Code to write the sixteen exercises with observable finish lines and reviewed the wording.
- **Commits:**
- **Looking back:**

### D5. Stable step keys and one deterministic ordering rule

- **When:** day 1
- **Area:** domain model, data
- **Context:** the path changes when the goal changes or the learner promotes a step. Finished work must survive that, and the same input must always give the same path.
- **Options considered:** identify steps by position in the path; identify them by generated IDs per plan; give each exercise a permanent key such as `go.http.fixed-json.v1` and derive order from one rule.
- **Choice:** permanent keys. Order is a single generic function: among the steps whose prerequisites are finished, take the earliest in preference order, where preference is promoted steps (with their open prerequisites) and then library order. A prerequisite outside the plan counts as satisfied.
- **Why:** completion records keyed by position break on the first reorder. One rule keeps promotion, skipping and removal consistent, and it is the same function that rejects cyclic prerequisites at startup. Trade-off: rewording an exercise's objective means minting a new key by hand.
- **Agent's role:** Claude Code wrote the ordering and the tests. While writing the promotion test it found that promoting a blocked step left its prerequisites behind, and changed promotion to bring them forward.
- **Commits:**
- **Looking back:**
