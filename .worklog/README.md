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
| Coding agent(s) and model(s) | Claude Code (Claude Fable 5.2); Codex CLI (gpt-6.2-astra) as design reviewer and independent tester |
| LLM used in the agent feature | Claude Haiku through the local `claude` CLI |
| Extensions built, if any | Learner-defined skills; undo a completion; revision history with diffs; failure injection flag; demo learner |

## Decisions

### D1. One Go binary with a server-rendered UI

- **When:** day 1
- **Area:** architecture, interface
- **Context:** the brief allows an API, a CLI or a UI. Judges watch a three-minute screen recording and then read the code for idiomatic Go.
- **Options considered:** a JSON API with a separate JavaScript front end; a CLI; one binary that renders HTML with `net/http` and `html/template`.
- **Choice:** one binary, standard-library routing and templates, embedded assets, no front-end build.
- **Why:** a UI shows five capabilities faster on video than a terminal. A second API surface would double the error contracts and tests without helping the demo. Trade-off: no machine-readable API.
- **Agent's role:** I asked Claude Code for a design, then had Codex review it read-only. Both agreed on this shape. Codex argued for fewer packages than the first draft (five instead of eight) and I took that.
- **Commits:** `d65fa72`, `1c5dc95`, `6c0be5a`
- **Looking back:** same choice. The whole interface is three templates and one small script, and the journey test drives it over plain HTTP.

### D2. Reach the model through the local `claude` CLI with a JSON schema

- **When:** day 1
- **Area:** agent feature, tooling
- **Context:** the service needs an LLM at run time, and the rules forbid secrets in the repo. I did not want an API key at all.
- **Options considered:** the Anthropic API with a key in the environment; a local model through Ollama; shelling out to the `claude` CLI in headless mode, which uses the developer's own login.
- **Choice:** the CLI, called with `--json-schema`, no tools, no MCP servers, no settings and no session persistence. The answer is read from the `structured_output` field of the result envelope.
- **Why:** no key to manage or leak, and the schema is enforced before the answer reaches Go. Trade-offs: a subprocess per call, about two to three seconds of latency, and anyone who wants live advice needs the CLI installed and signed in. The service must therefore work fully without it.
- **Agent's role:** Claude Code first proposed an API key. I asked why a key was needed and steered it to the subscription login. It then ran two spike calls: one success, and one forced failure with an unknown model. The failure taught us that the CLI exits 1 and still prints an envelope with `is_error: true` and `subtype: "success"`, so the decoder trusts `is_error` and ignores `subtype`. The sanitised envelopes are the test fixtures.
- **Commits:** `e337ee0`, `d136681`
- **Looking back:** same choice for a tool that runs on the developer's own machine. It would not suit a hosted service, where I would use the API behind the same `Proposer` interface.

### D3. The skill graph is for browsing; prerequisites are authored between exercises

- **When:** day 1
- **Area:** data, domain model
- **Context:** `skills.json` has 100 nodes with only a name and a parent. The gap analysis must start from it, and a path needs an order.
- **Options considered:** treat a parent as a prerequisite of its children; ask the model to invent prerequisites at run time; use the graph only to name, browse and match skills, and write prerequisites by hand between concrete exercises.
- **Choice:** the third. Parent links feed breadcrumbs only. Free-text goals are matched against whole skill names and a short alias list, and the result is a suggestion the learner confirms.
- **Why:** the graph files Kotlin under Android and RabbitMQ under DevOps, so parent-as-prerequisite would tell a backend developer to learn Android first. Model-invented prerequisites would make the order depend on a call that can fail. Trade-off: hand-written exercises cover few skills; the rest get a generic exercise.
- **Agent's role:** Claude Code's first draft used parents as prerequisites. Codex's review pointed at the Kotlin and RabbitMQ edges and I overruled the draft. Writing the matcher test also exposed that "Design a REST API" matched the Design skill, so that one name is excluded from matching.
- **Commits:** `cb0ef2e`, `d2905cd`, `f300edf`
- **Looking back:** same choice. With more time I would author exercises for more skills, since a generic exercise is the weakest part of a path.

### D4. Skip what the learner knows instead of discounting time

- **When:** day 1
- **Area:** domain model
- **Context:** the brief asks for a tool that tells you what to skip because you know it from another language, and for durations on the path.
- **Options considered:** shorten every estimate by a percentage when a related skill is known; raise the learner's level automatically when a step is ticked; give each exercise the level it reaches, skip it outright when the learner is already there, and leave levels to the learner.
- **Choice:** the third. Levels have four anchored values. An exercise at or below the assessed level is listed as skipped with the reason. Estimates are fixed per exercise and capped at 60 minutes. Skills without authored exercises get one generic exercise per missing level, with a concrete finish line.
- **Why:** a "35% faster" figure would be invented precision, and one ticked box does not prove independent ability. Trade-off: the plan cannot express "this takes you less time", only "you do not need this".
- **Agent's role:** Claude Code proposed sibling-based discounts. Codex called them invented precision and I agreed. I asked Claude Code to write the sixteen exercises with observable finish lines and reviewed the wording.
- **Commits:** `d2905cd`, `5dec406`
- **Looking back:** same choice. I would add a way for the learner to say an estimate was wrong, and adjust later ones from that.

### D5. Stable step keys and one deterministic ordering rule

- **When:** day 1
- **Area:** domain model, data
- **Context:** the path changes when the goal changes or the learner promotes a step. Finished work must survive that, and the same input must always give the same path.
- **Options considered:** identify steps by position in the path; identify them by generated IDs per plan; give each exercise a permanent key such as `go.http.fixed-json.v1` and derive order from one rule.
- **Choice:** permanent keys. Order is a single generic function: among the steps whose prerequisites are finished, take the earliest in preference order, where preference is promoted steps (with their open prerequisites) and then library order. A prerequisite outside the plan counts as satisfied.
- **Why:** completion records keyed by position break on the first reorder. One rule keeps promotion, skipping and removal consistent, and it is the same function that rejects cyclic prerequisites at startup. Trade-off: rewording an exercise's objective means minting a new key by hand.
- **Agent's role:** Claude Code wrote the ordering and the tests. While writing the promotion test it found that promoting a blocked step left its prerequisites behind, and changed promotion to bring them forward. The store tests later showed that reopening a finished step produced an empty diff, so the diff gained a reopened category.
- **Commits:** `d2905cd`, `5dec406`, `01e3ff4`
- **Looking back:** same choice. The reopened category should have been in the first version of the diff; a test found it one commit later.

### D6. SQLite with versioned edits and one path for every change

- **When:** day 1
- **Area:** data, persistence
- **Context:** progress must survive restarts, the path changes while the learner works, and a browser can send the same click twice or act on a stale page.
- **Options considered:** a JSON file rewritten on each change; SQLite through cgo (`mattn/go-sqlite3`); SQLite through the pure-Go `modernc.org/sqlite` with hand-written SQL.
- **Choice:** `modernc.org/sqlite`, one connection, strict tables. Every profile has a version. Each edit runs in one transaction that checks the version, applies the change, recalculates the plan and records a revision with the diff when the plan changed. Completing a finished step is a no-op that ignores the version.
- **Why:** no C compiler is needed on Windows or by a judge. One code path for changes means a refused or failed edit can never leave half a change behind, and the recalculation doubles as validation: an edit that makes the plan impossible is rolled back. Trade-off: the store depends on the domain package and holds some orchestration that a larger system would put in a service layer.
- **Agent's role:** Codex proposed the version check and the idempotent completion; Claude Code designed the single `revise` path and dropped Codex's seeded `skills` table, because catalog skills already live in the embedded graph. No model call happens inside a transaction.
- **Commits:** `19f32f8`
- **Looking back:** same choice. I would move plan recalculation out of the store if a second kind of storage ever appeared.

### D7. Target Go 1.27 and use generic methods where the caller picks the type

- **When:** day 1
- **Area:** tooling, language
- **Context:** Go 1.27 allows a method to declare its own type parameters. The transaction helper returns whatever the caller's function returns.
- **Options considered:** stay on Go 1.25 and write the helper as a package function taking the store; return `any` and assert; raise the module to Go 1.27 and write `func (s *Store) inTx[T any](...)`.
- **Choice:** Go 1.27, with the rule that a generic method is used only where its result type is chosen by the caller.
- **Why:** the method reads naturally at every call site and keeps the helper next to the connection it guards. Trade-offs: judges need Go 1.27, which older toolchains fetch automatically, and editor tooling that predates the feature flags the method although the compiler and `go vet` accept it.
- **Agent's role:** I asked Claude Code to use the new generic methods where they apply. It first compiled a test program to confirm the toolchain supports them, kept them out of the pure domain package where nothing needed one, and introduced the first one here. The second is `Client.Ask[T]`, which decodes the model's answer into the caller's type.
- **Commits:** `19f32f8`, `d136681`
- **Looking back:** same choice, with one cost I underestimated: the editor marks both methods as errors, which is noise in every review.

### D8. The model chooses among legal moves; the server owns the rules

- **When:** day 1
- **Area:** agent feature
- **Context:** the brief wants an LLM doing real work, and scores how the feature behaves when the call fails.
- **Options considered:** let the model generate the whole path; let the model extract skills from the goal and reorder the full path; give the model one job: the learner says what they want from the next session, and the model picks one of the ready steps (or keeps the current one and says why) and rewrites the exercise for that learner.
- **Choice:** the third. The request lists the ready steps with their keys and the waiting steps with what they wait for. The JSON schema limits the answer's step key to the keys offered, Go validates the answer again, and the learner must click Apply. The built-in answer is computed before the model is asked.
- **Why:** the model's work is visible (a different step, a reason, an exercise that names what carries over), yet it cannot corrupt the plan, and a failed call costs nothing but the tailoring. Trade-off: the model cannot add steps or skills. Extracting skills from a free-text goal stays with the name matcher.
- **Agent's role:** Claude Code's draft had two model jobs; Codex argued for one and I chose it. A live trial then showed the flagship question ("an endpoint before standup") could not be granted, because the endpoint exercise needed the function-porting exercise first. I judged that prerequisite too strict and removed it. The prompt is pinned by a golden file.
- **Commits:** `70bad4b`
- **Looking back:** same choice. The endpoint fix was committed under D3 because it changed the exercise data, not the advisor. Next I would let the model propose a new exercise for a skill that only has a generic one.

### D9. Classify failures from structured fields, never retry automatically, and make failure reproducible

- **When:** day 1
- **Area:** agent feature, resilience, testing
- **Context:** a subprocess that calls a network service fails in many ways, and the demo has to show one on purpose.
- **Options considered:** treat any error as "advisor unavailable"; retry once on every error; classify each failure, show a specific message and remedy, leave retrying to a button, and inject failures through a wrapper around the model.
- **Choice:** the third. Kinds: disabled, not installed, not signed in, busy, rate limited, timeout, unreadable, no answer, invalid advice, provider error. Classification reads the envelope's `is_error`, `api_error`, `api_error_type` and status, never its prose. Output is capped, one call runs at a time, and a deadline kills the process. `-demo-fault=2:timeout` makes the second call fail through the ordinary path and labels it as simulated.
- **Why:** the CLI already retries transient API errors, so a second 20-second wait would be spent on failures that mostly cannot succeed (no login, quota, illegal advice). A specific message tells the learner whether to wait, sign in or install. Trade-off: one transient failure costs the learner a click.
- **Agent's role:** Claude Code captured real envelopes for a wrong model and for a missing login (using an empty config directory, so the real login was untouched) and built the fake-CLI tests by re-running the test binary. I asked for a manual check of Windows process cleanup: a real call cut off at 400 ms returned in 414 ms and the `claude.exe` count was the same before and after.
- **Commits:** `d136681`, `70bad4b`, `6c0be5a`
- **Looking back:** same choice, but killing only the direct child was not enough: D11 found that a grandchild survived. The call now owns its whole process tree.

### D10. Plain forms, one error path, and suggestions held on the server

- **When:** day 1
- **Area:** interface
- **Context:** the UI has to show a model call that takes several seconds, refuse stale or invalid submissions without losing the learner, and never store text the server did not check.
- **Options considered:** client-side rendering against a JSON API; polling or server-sent events for the model call; plain forms with a synchronous call, redirects after every change, and one function that turns any failure into the current page plus an explanation.
- **Choice:** the third. Handlers return an error and write only on success. A suggestion is kept in memory under a random token for ten minutes; Apply sends the token, not the text. A few lines of JavaScript add the waiting state; the forms work without it. Cross-origin form posts are refused by the standard library's protection.
- **Why:** a 20-second ceiling does not justify a job queue. With one error path, a stale click, a blocked step and a bad level all end the same way: status code, reason, and the page as it now is. Trade-off: a failed form submission does not keep what was typed.
- **Agent's role:** Claude Code built the pages and checked them by screenshot. The automation browser's window was hidden, so it took screenshots with a headless browser instead. The journey test drives the real store and advisor service with a scripted model.
- **Commits:** `1c5dc95`, `12bd4ef`
- **Looking back:** mostly the same. I would keep typed input when a submission is refused, and give the skill table a proper layout below 500 pixels.

### D11. A second agent tests what the first one built

- **When:** day 1
- **Area:** testing, process
- **Context:** every test so far was written by the agent that wrote the code, so both shared the same blind spots.
- **Options considered:** more tests from the same agent; a read-only review; give a second agent a throwaway clone, tell it to break things, and require a failing test for every claim.
- **Choice:** the third, with Codex as the tester, while Claude Code added randomised tests of its own and ran the race detector under Linux.
- **Why:** a finding with a failing test cannot be argued with. Codex returned 17. The ones that mattered: accepting "keep this step" quietly undid an earlier promotion; a CLI run that printed an answer and exited with a failure was trusted; an unknown form action was treated as Save; a cancelled call left grandchild processes running; a panic inside a transaction blocked the only connection. All 17 are fixed and its tests are kept as `review_*_test.go`.
- **Agent's role:** I asked for thorough testing with Codex. Claude Code wrote the brief, checked each finding against the code, and fixed them. It declined one suggestion, recovering from a panic in the model adapter, because a panic is a bug to surface. Its own browser run then found one more that neither agent's tests had: Enter in the goal box pressed "Use template".
- **Commits:** `a409246`, `1071e50`, `a34c081`, `9d66152`, `2e8c64a`, `1598298`
- **Looking back:** I would bring the second agent in after each phase, not at the end. Most findings sat in code written hours earlier.

## Anything else

- **Timing:** I started after the submission deadline, and built everything in one long session. Every "day 1" above is that session; the commit timestamps show the real order.
- **How the session ran:** one phase at a time (domain, store, agent feature, interface), with a report and my go-ahead between phases. The scrubbed session log is in `.worklog/sessions/`.
- **Checked by hand, not by a test:** the pages in a real browser (a scripted run of real clicks and keystrokes in headless Chrome, 63 checks), live model calls, and process cleanup on Windows.
- **Last review:** before submitting I had Codex read the finished repository once more, read-only. It raised 20 points. Claude Code fixed the ones a learner could meet (advice shown for a path that changed during the call, model text made only of invisible characters, a body that is not a form, a template title left behind, two exercises that contradicted each other) and two weak tests. Left as they are, on purpose: the short window before a new CLI process joins its Windows job object, the demo learner being written in three edits, and the ordering helper staying generic.
- **Race detector:** it needs a C compiler on Windows, so the suite runs under it on Linux (WSL) and is clean there.
- **Not done:** a layout for narrow screens, and exercises for most of the 100 skills.
