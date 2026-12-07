package control

import (
	"context"
	"errors"
	"time"

	"github.com/mr-karan/writ/internal/sqldb"
)

// MigratedVersion is the state version a migration stores: the first of
// its stack@env on the http backend.
const MigratedVersion = 1

// StateMigrate moves the newest state of a stack@env on S3 to the http
// backend that writ serve keeps.
type StateMigrate struct {
	Env, Stack string
	// Lineage and Serial name the serial that the migration pulled, and
	// Seq is the place of that read, as IndexWrite.Seq.
	Lineage string
	Serial  int64
	Seq     int64
	// SHA256 is of the state's bytes as the bucket held them, and Sealed
	// those bytes sealed for MigratedVersion, as the http backend seals a
	// state it stores. Set is the secret set sealed for MigratedVersion.
	SHA256 string
	Sealed []byte
	Set    []byte
	// Rows are the state index read from the state.
	Rows   []IndexRow
	Person string
	At     time.Time
	// Audit is the migration's audit row, written with the state.
	Audit Entry
}

// StateMigration records an S3 migration that requires a stack@env to
// use the http backend. A state move can copy it to the destination.
type StateMigration struct {
	Lineage string
	Serial  int64
	Person  string
	At      time.Time
}

// StateHome is where writ serve keeps the state of a stack@env, which a
// plan and an apply check against the backend the stack's code declares.
type StateHome struct {
	// MovedTo is the new stack name when the HTTP state moved away.
	MovedTo string
	// MovedIn reports that writ state move transferred HTTP state here.
	MovedIn bool
	// Migrated is the migration marker for the stack@env, if it has one.
	Migrated *StateMigration
	// HTTP reports a state version on the http backend.
	HTTP bool
	// S3Serial is the newest serial on S3 that writ serve read, 0 when
	// it read none.
	S3Serial int64
}

var (
	// ErrMigrated means writ state migrate moved the stack@env already.
	ErrMigrated = errors.New("the state of the stack moved to the http backend already")
	// ErrHTTPState means the stack@env has a state version on the http
	// backend, which a migration would hide.
	ErrHTTPState = errors.New("the stack has a state version on the http backend")
	// ErrUnadopted means the newest serial on S3 has no secret set: no
	// apply of writ serve wrote it and no person adopted it.
	ErrUnadopted = errors.New("the newest serial on S3 has no secret set")
)

// StateMigrationOf returns the migration marker for a stack@env, or ErrNotFound
// when the stack has none.
func (s *Store) StateMigrationOf(ctx context.Context, env, stack string) (StateMigration, error) {
	return stateMigration(ctx, s.db, env, stack)
}

func stateMigration(ctx context.Context, q rowQuerier, env, stack string) (StateMigration, error) {
	var m StateMigration
	var at int64
	err := q.QueryRowContext(ctx, "SELECT lineage, serial, person, migrated_at FROM state_migrations WHERE env = ? AND stack = ?", env, stack).
		Scan(&m.Lineage, &m.Serial, &m.Person, &at)
	if errors.Is(err, sqldb.ErrNoRows) {
		return StateMigration{}, ErrNotFound
	}
	if err != nil {
		return StateMigration{}, err
	}
	m.At = fromMS(at)
	return m, nil
}

// StateHomeOf returns where writ serve keeps the state of a stack@env.
func (s *Store) StateHomeOf(ctx context.Context, env, stack string) (StateHome, error) {
	var h StateHome
	m, err := s.StateMigrationOf(ctx, env, stack)
	switch {
	case err == nil:
		h.Migrated = &m
	case !errors.Is(err, ErrNotFound):
		return StateHome{}, err
	}
	err = s.db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM tfstate_versions WHERE env = ? AND stack = ?),
		COALESCE((SELECT serial FROM state_serials WHERE env = ? AND stack = ? ORDER BY read_seq DESC LIMIT 1), 0),
		COALESCE((SELECT moved_to FROM state_moves WHERE env = ? AND stack = ?), ''),
		EXISTS (SELECT 1 FROM state_moves WHERE env = ? AND moved_to = ?)`,
		env, stack, env, stack, env, stack, env, stack).Scan(&h.HTTP, &h.S3Serial, &h.MovedTo, &h.MovedIn)
	return h, err
}

// MigrateState stores m's state as the first state version of its
// stack@env on the http backend, with its secret set, replaces the state
// index with m.Rows, marks the stack@env migrated, and writes m.Audit, in
// one transaction. It stores nothing when m's serial is no longer the
// newest read of the stack@env on S3 (ErrNotNewest), that serial has no
// secret set (ErrUnadopted), an apply of the stack@env runs
// (ErrApplyRuns), the stack@env was migrated (ErrMigrated), or it has a
// state version on the http backend (ErrHTTPState). Like an adoption, it
// makes the stack@env's drift check due.
func (s *Store) MigrateState(ctx context.Context, m StateMigrate) error {
	if len(m.Sealed) == 0 || len(m.Set) == 0 || m.Seq <= 0 || m.Lineage == "" || m.Serial <= 0 {
		return errors.New("a migration needs a sealed state, a sealed secret set, and the read of its serial")
	}
	return s.db.Write(ctx, func(tx *sqldb.Tx) error {
		if err := takeTurn(ctx, tx, m.Env, m.Stack); err != nil {
			return err
		}
		if err := checkStateMoved(ctx, tx, m.Env, m.Stack); err != nil {
			return err
		}
		// Each read of the stack@env takes its place under this row's
		// lock, so the newest read cannot change before the commit.
		var seq int64
		err := tx.QueryRowContext(ctx, "SELECT read_seq FROM state_s3_stacks WHERE env = ? AND stack = ?"+forUpdate(tx), m.Env, m.Stack).Scan(&seq)
		switch {
		case errors.Is(err, sqldb.ErrNoRows) || err == nil && seq != m.Seq:
			return ErrNotNewest
		case err != nil:
			return err
		}
		n, err := newestState(ctx, tx, m.Env, m.Stack, BackendS3, forUpdate(tx))
		switch {
		case errors.Is(err, ErrNotFound):
			return ErrNotNewest
		case err != nil:
			return err
		case n.Serial != m.Serial || n.Lineage != m.Lineage:
			return ErrNotNewest
		case !n.HasSet:
			return ErrUnadopted
		case n.Applying != "":
			return ErrApplyRuns
		}
		switch _, err := stateMigration(ctx, tx, m.Env, m.Stack); {
		case err == nil:
			return ErrMigrated
		case !errors.Is(err, ErrNotFound):
			return err
		}
		var has bool
		if err := tx.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM tfstate_versions WHERE env = ? AND stack = ?)", m.Env, m.Stack).Scan(&has); err != nil {
			return err
		}
		if has {
			return ErrHTTPState
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO tfstate_versions (env, stack, version, serial, lineage, sha256, run_id, created_at, sealed, index_secrets)
			VALUES (?, ?, ?, ?, ?, ?, '', ?, ?, ?)`, m.Env, m.Stack, MigratedVersion, m.Serial, m.Lineage, m.SHA256, m.At.UnixMilli(), m.Sealed, m.Set); err != nil {
			return err
		}
		w := IndexWrite{Env: m.Env, Stack: m.Stack, Backend: BackendHTTP, Version: MigratedVersion, At: m.At, Rows: m.Rows}
		if _, err := replaceIndex(ctx, tx, w); err != nil {
			return err
		}
		// A write outside Writ that the index marked was of the S3 object,
		// which writ serve no longer reads.
		if _, err := tx.ExecContext(ctx, "UPDATE state_index_stacks SET outside_serial = 0, outside_at = 0, adopted_at = ? WHERE env = ? AND stack = ?",
			m.At.UnixMilli(), m.Env, m.Stack); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO state_migrations (env, stack, lineage, serial, person, migrated_at) VALUES (?, ?, ?, ?, ?, ?)",
			m.Env, m.Stack, m.Lineage, m.Serial, m.Person, m.At.UnixMilli()); err != nil {
			return err
		}
		return insertAudit(ctx, tx, m.Audit)
	})
}
