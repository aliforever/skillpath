# Skillpath

A local service that takes a developer's current skills and a goal, and returns a learning path they can work through one short session at a time.

**Stack built in: Go.**

Entry for the "Go beyond your stack" challenge of the Proxify Agentic Engineering hackathon. The brief is in [docs/challenge-brief.md](docs/challenge-brief.md) and the decision log is in [.worklog/README.md](.worklog/README.md).

## Run it locally

You need Go 1.27 or newer. An older Go downloads it automatically unless `GOTOOLCHAIN=local` is set.

```
go run ./cmd/skillpath
```

Then open http://127.0.0.1:8080. Use `-listen` to change the address.

## Status

Work in progress. This file grows with the service.
