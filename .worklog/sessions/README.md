# Session logs

One Claude Code session built this repository.

| File | What it is |
|---|---|
| `session-01.jsonl` | Every developer message, agent message, tool call and tool result, in order. One JSON object per line. |
| `session-01.md` | The same log as a reading copy. Long tool inputs and outputs are cut short. |

The Codex design review is inside the log: the prompt is a tool call and the answer is its result.

Removed before publishing: home-directory paths (shown as `~`), email addresses, names, IP addresses, account and session IDs, tokens, the agent's private reasoning, images, system reminders and memory notes injected by the tool, and one listing of unrelated folders, a dump of the PATH variable and the results of memory searches. Replaced text is marked, for example `[name]` or `[private]`.

The log covers the session up to the commit that added it.
