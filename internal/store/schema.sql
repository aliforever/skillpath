-- Schema version 1. Skill IDs are text: "s:<n>" for the embedded catalog,
-- "c:<n>" for a row in custom_skills. Timestamps are RFC 3339 in UTC.

CREATE TABLE profiles (
    id              INTEGER PRIMARY KEY,
    label           TEXT    NOT NULL,
    goal_kind       TEXT    NOT NULL DEFAULT 'project'
                    CHECK (goal_kind IN ('role', 'project', 'stack')),
    goal_text       TEXT    NOT NULL DEFAULT '',
    template_key    TEXT    NOT NULL DEFAULT '',
    session_minutes INTEGER NOT NULL DEFAULT 20
                    CHECK (session_minutes BETWEEN 0 AND 240),
    -- Incremented by every edit. An edit names the version it was made
    -- against and is refused when the profile has moved on.
    version         INTEGER NOT NULL DEFAULT 1,
    created_at      TEXT    NOT NULL
) STRICT;

CREATE TABLE custom_skills (
    id         INTEGER PRIMARY KEY,
    profile_id INTEGER NOT NULL REFERENCES profiles (id) ON DELETE CASCADE,
    name       TEXT    NOT NULL COLLATE NOCASE,
    UNIQUE (profile_id, name)
) STRICT;

CREATE TABLE assessments (
    profile_id INTEGER NOT NULL REFERENCES profiles (id) ON DELETE CASCADE,
    skill_id   TEXT    NOT NULL,
    level      INTEGER NOT NULL CHECK (level BETWEEN 0 AND 3),
    experience TEXT    NOT NULL DEFAULT '',
    PRIMARY KEY (profile_id, skill_id)
) STRICT, WITHOUT ROWID;

CREATE TABLE requirements (
    profile_id INTEGER NOT NULL REFERENCES profiles (id) ON DELETE CASCADE,
    skill_id   TEXT    NOT NULL,
    target     INTEGER NOT NULL CHECK (target BETWEEN 1 AND 3),
    PRIMARY KEY (profile_id, skill_id)
) STRICT, WITHOUT ROWID;

-- A completion is kept even when its step leaves the plan, so the credit
-- returns if the requirement does. The title is copied for that case.
CREATE TABLE completions (
    profile_id   INTEGER NOT NULL REFERENCES profiles (id) ON DELETE CASCADE,
    step_key     TEXT    NOT NULL,
    title        TEXT    NOT NULL,
    completed_at TEXT    NOT NULL,
    PRIMARY KEY (profile_id, step_key)
) STRICT, WITHOUT ROWID;

-- Advice the learner accepted for a step: an exercise tailored to them,
-- and optionally a request to bring the step forward.
CREATE TABLE advice (
    profile_id       INTEGER NOT NULL REFERENCES profiles (id) ON DELETE CASCADE,
    step_key         TEXT    NOT NULL,
    promoted         INTEGER NOT NULL CHECK (promoted IN (0, 1)),
    exercise         TEXT    NOT NULL,
    done_when        TEXT    NOT NULL,
    reason           TEXT    NOT NULL,
    accepted_version INTEGER NOT NULL,
    PRIMARY KEY (profile_id, step_key)
) STRICT, WITHOUT ROWID;

-- One row per edit that changed the plan, with what changed.
CREATE TABLE revisions (
    profile_id        INTEGER NOT NULL REFERENCES profiles (id) ON DELETE CASCADE,
    version           INTEGER NOT NULL,
    created_at        TEXT    NOT NULL,
    reason            TEXT    NOT NULL,
    changes           TEXT    NOT NULL,
    remaining_minutes INTEGER NOT NULL,
    PRIMARY KEY (profile_id, version)
) STRICT, WITHOUT ROWID;
