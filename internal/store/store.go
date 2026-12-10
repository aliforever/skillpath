// Package store keeps learner profiles in SQLite. Every edit is one
// transaction that checks the profile version, applies the change,
// recalculates the plan and records what changed.
package store

import (
	"context"
	"database/sql"
	_ "embed"
	"errors"
	"fmt"
	"time"

	_ "modernc.org/sqlite" // registers the "sqlite" driver

	"github.com/aliforever/skillpath/internal/learning"
)

var (
	// ErrNotFound reports that the profile does not exist.
	ErrNotFound = errors.New("profile not found")
	// ErrConflict reports that the profile changed after the caller read
	// it. The caller should reload and try again.
	ErrConflict = errors.New("profile was changed by another edit")
	// ErrNotReady reports that a step cannot be completed or promoted
	// because it is not a ready step of the current plan.
	ErrNotReady = errors.New("step is not ready")
)

// FieldError reports input the learner can correct.
type FieldError struct {
	Field   string
	Problem string
}

func (e *FieldError) Error() string { return e.Field + " " + e.Problem }

//go:embed schema.sql
var schema string

const schemaVersion = 1

// Store is a SQLite-backed profile store. It is safe for concurrent use.
type Store struct {
	db  *sql.DB
	lib *learning.Library
	now func() time.Time
}

// Open opens the database file at path, creating it and its schema when
// needed. Plans are calculated against lib.
func Open(ctx context.Context, path string, lib *learning.Library) (*Store, error) {
	// The pragmas are applied to every new connection by the driver.
	dsn := path + "?_pragma=foreign_keys(1)&_pragma=busy_timeout(3000)&_pragma=journal_mode(WAL)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", path, err)
	}
	// One connection serialises transactions, which suits a local
	// single-user service and rules out "database is locked" errors.
	db.SetMaxOpenConns(1)

	s := &Store{db: db, lib: lib, now: time.Now}
	if err := s.migrate(ctx); err != nil {
		return nil, errors.Join(fmt.Errorf("prepare %s: %w", path, err), db.Close())
	}
	return s, nil
}

// Close releases the database.
func (s *Store) Close() error { return s.db.Close() }

func (s *Store) migrate(ctx context.Context) error {
	_, err := s.inTx(ctx, func(tx *sql.Tx) (struct{}, error) {
		var version int
		if err := tx.QueryRowContext(ctx, `PRAGMA user_version`).Scan(&version); err != nil {
			return struct{}{}, err
		}
		switch version {
		case schemaVersion:
			return struct{}{}, nil
		case 0:
			if _, err := tx.ExecContext(ctx, schema); err != nil {
				return struct{}{}, fmt.Errorf("create schema: %w", err)
			}
			// PRAGMA takes no bound parameters; the value is a constant.
			_, err := tx.ExecContext(ctx, fmt.Sprintf(`PRAGMA user_version = %d`, schemaVersion))
			return struct{}{}, err
		default:
			return struct{}{}, fmt.Errorf("database has schema version %d, this build understands %d", version, schemaVersion)
		}
	})
	return err
}

// inTx runs fn in a transaction and returns its result. The transaction
// commits when fn succeeds and rolls back when it fails. Everything fn
// does must go through tx: the store has a single connection, so a query
// on s.db from inside fn would wait for itself.
func (s *Store) inTx[T any](ctx context.Context, fn func(tx *sql.Tx) (T, error)) (T, error) {
	var zero T
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return zero, fmt.Errorf("begin: %w", err)
	}
	// The store has one connection. If fn panics, the transaction must
	// still give it back, or every later call would wait forever.
	committed := false
	defer func() {
		if !committed {
			_ = tx.Rollback()
		}
	}()

	v, err := fn(tx)
	if err != nil {
		if rbErr := tx.Rollback(); rbErr != nil && !errors.Is(rbErr, sql.ErrTxDone) {
			return zero, errors.Join(err, fmt.Errorf("rollback: %w", rbErr))
		}
		return zero, err
	}
	err = tx.Commit()
	committed = true // a failed commit has already ended the transaction
	if err != nil {
		return zero, fmt.Errorf("commit: %w", err)
	}
	return v, nil
}

// timeLayout is RFC 3339 in UTC with a fixed number of fractional digits,
// so that stored times sort as text in the order they happened.
const timeLayout = "2006-01-02T15:04:05.000000000Z"

func stamp(t time.Time) string { return t.UTC().Format(timeLayout) }
