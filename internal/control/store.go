// Package control is writ serve's own store: the configs it ran with, their
// teams and grants, the kept plans, runs, overrides, sessions,
// used token ids, an audit row for every API call and decision, and the
// state OpenTofu stacks keep on writ serve's http backend.
//
// One schema and one code path run on both engines, through internal/sqldb:
// Postgres for a team, where the tables live in the schema writ_control,
// and SQLite under writ serve --dev, where they live in control.db.
// Callers see the types below, never rows.
package control

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"net/url"
	"os"
	"time"

	"github.com/mr-karan/writ/internal/sqldb"
)

// Schema is the Postgres schema of the control plane's tables.
const Schema = "writ_control"

// migrationLock serializes migrations of one Postgres database across
// processes.
const migrationLock = 735300

// what names the control database in errors.
const what = "control database"

//go:embed migrations/*.sql
var migrations embed.FS

// Store is an open control database.
type Store struct {
	db *sqldb.DB
}

// ErrNotFound means no row has the key asked for.
var ErrNotFound = errors.New("not found")

// ErrReplay means the token id already made a write of this kind.
var ErrReplay = errors.New("this token was already used for this operation")

// Options configures Open.
type Options struct {
	Location string
	// ConnectTimeout bounds a Postgres connection. Zero uses five seconds.
	ConnectTimeout time.Duration
}

// Open opens the control database at location and applies every migration
// it has not applied yet: a postgres:// URL, or the path of a SQLite file.
// A database migrated by a newer writ is refused.
func Open(ctx context.Context, opts Options) (*Store, error) {
	s, err := openStore(opts, "writ serve", false)
	if err != nil {
		return nil, err
	}
	if err := s.db.Migrate(ctx, controlMigrations()); err != nil {
		s.db.Close()
		return nil, err
	}
	return s, nil
}

// OpenForRekey opens an existing control database without applying schema
// migrations. The server that owns the database applies migrations on startup.
func OpenForRekey(ctx context.Context, location string, dryRun bool) (*Store, error) {
	if !sqldb.IsPostgres(location) {
		if _, err := os.Stat(location); err != nil {
			return nil, fmt.Errorf("open control database: %w", err)
		}
	}
	s, err := openStore(Options{Location: location}, "writ serve rekey", dryRun)
	if err != nil {
		return nil, err
	}
	if err := s.db.CheckMigrations(ctx, controlMigrations()); err != nil {
		s.Close()
		return nil, err
	}
	return s, nil
}

func controlMigrations() sqldb.Migrations {
	return sqldb.Migrations{Files: migrations, Dir: "migrations", Schema: Schema, Lock: migrationLock, What: what, Now: time.Now}
}

func openStore(opts Options, appName string, readOnly bool) (*Store, error) {
	location := opts.Location
	s := &Store{}
	var err error
	if sqldb.IsPostgres(location) {
		if err := CheckURL(location); err != nil {
			return nil, err
		}
		s.db, err = sqldb.OpenPostgres(location, sqldb.PostgresOptions{SearchPath: Schema, AppName: appName, MaxConns: 16, What: what, ConnectTimeout: opts.ConnectTimeout, ReadOnly: readOnly})
		if errors.Is(err, sqldb.ErrBadURL) {
			return nil, errors.New("invalid control database URL")
		}
	} else {
		mode := sqldb.Durable
		if readOnly {
			mode = sqldb.ReadOnly
		}
		s.db, err = sqldb.OpenSQLite(location, mode, what)
	}
	if err != nil {
		return nil, fmt.Errorf("open control database: %w", err)
	}
	return s, nil
}

// CheckURL refuses a database URL that is not postgres:// or that holds a
// password. A password belongs in a passfile, named by the URL's passfile
// parameter or PGPASSFILE, because the URL is in the config and the config
// holds no secret.
func CheckURL(rawURL string) error {
	u, err := url.Parse(rawURL)
	if err != nil || (u.Scheme != "postgres" && u.Scheme != "postgresql") {
		return errors.New("the database URL must be postgres://")
	}
	if _, has := u.User.Password(); has || u.Query().Has("password") {
		return errors.New("the database URL holds a password; put it in a passfile and name it with ?passfile=")
	}
	return nil
}

func (s *Store) Close() { s.db.Close() }

// Statements returns the number of SQL statements sent through this store.
func (s *Store) Statements() int64 { return s.db.Statements() }

// Changes counts the writes of this store, but for audit rows, a session's
// last use, and when a state on S3 was last looked at. While it stays the
// same, the store's other rows are the same: one writ serve runs on a
// control database.
func (s *Store) Changes() int64 { return s.db.Changes() }

// Ping checks the database answers.
func (s *Store) Ping(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	return s.db.Ping(ctx)
}

// fromMS reads a time the store keeps as Unix milliseconds.
func fromMS(ms int64) time.Time { return time.UnixMilli(ms).UTC() }

// Environments lists environments with a state, indexed or not, or plans,
// including plans that have not reached state preparation yet.
func (s *Store) Environments(ctx context.Context) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT env FROM ("+stateStacks+") t UNION SELECT env FROM plans ORDER BY env")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var env string
		if err := rows.Scan(&env); err != nil {
			return nil, err
		}
		out = append(out, env)
	}
	return out, rows.Err()
}
