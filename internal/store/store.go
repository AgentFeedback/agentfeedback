// docs/implementation-rules/internal-store.md#package-boundary-and-conventions
package store

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"embed"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	sqlitedrv "modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"

	"github.com/agentfeedback/agentfeedback/v4/pkg/schema"
)

//go:embed migrations/*.sql
var migrationsFS embed.FS

// docs/operate.md#upgrading-and-downgrading
var ErrSchemaTooNew = errors.New("database schema is newer than this binary supports")

// docs/contributing/invariants.md#migrations-are-forward-only-and-append-only
var ErrForeignDatabase = errors.New("database was not created by this version of agentfeedback")

// docs/implementation-rules/internal-store.md#opening-and-migrating
const applicationID = 0x61666231

// docs/implementation-rules/internal-store.md#the-q-search-function
const lowerFunc = "af_lower"

func init() {
	// docs/implementation-rules/internal-store.md#the-q-search-function
	sqlitedrv.MustRegisterDeterministicScalarFunction(lowerFunc, 1,
		func(_ *sqlitedrv.FunctionContext, args []driver.Value) (driver.Value, error) {
			switch v := args[0].(type) {
			case string:
				return schema.LowerSimple(v), nil
			case []byte:
				return schema.LowerSimple(string(v)), nil
			default:
				return v, nil
			}
		})
}

// docs/implementation-rules/internal-store.md#connection-pools-and-the-write-lock
type DB struct {
	writer     *sql.DB
	reader     *sql.DB
	path       string
	busyWrites atomic.Int64
}

const readerMaxConns = 4

const busyTimeout = 5 * time.Second

func dsn(path string, immediate bool) string {
	q := url.Values{}
	q.Add("_pragma", "journal_mode(WAL)")
	q.Add("_pragma", "busy_timeout("+strconv.FormatInt(busyTimeout.Milliseconds(), 10)+")")
	q.Add("_pragma", "synchronous(NORMAL)")
	q.Add("_pragma", "foreign_keys(ON)")
	if immediate {
		q.Set("_txlock", "immediate")
	}

	return FileURI(path, q)
}

func Open(ctx context.Context, path string) (*DB, error) {
	writer, err := sql.Open("sqlite", dsn(path, true))
	if err != nil {
		return nil, fmt.Errorf("open sqlite writer at %s: %w", path, err)
	}
	writer.SetMaxOpenConns(1)

	reader, err := sql.Open("sqlite", dsn(path, false))
	if err != nil {
		_ = writer.Close()
		return nil, fmt.Errorf("open sqlite reader at %s: %w", path, err)
	}
	reader.SetMaxOpenConns(readerMaxConns)

	db := &DB{writer: writer, reader: reader, path: path}

	if err := pingWhileBusy(ctx, writer); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("open sqlite database at %s: %w", path, err)
	}
	if err := db.migrate(ctx); err != nil {
		_ = db.Close()
		return nil, err
	}

	return db, nil
}

// docs/implementation-rules/internal-store.md#connection-pools-and-the-write-lock
func pingWhileBusy(ctx context.Context, db *sql.DB) error {
	deadline := time.Now().Add(busyTimeout)
	var last error
	for {
		err := db.PingContext(ctx)
		if err != nil && last != nil && ctx.Err() != nil && !IsBusy(err) {
			return fmt.Errorf("%w (last attempt: %w)", ctx.Err(), last)
		}
		if err == nil || !IsBusy(err) || time.Now().After(deadline) {
			return err
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("%w (last attempt: %w)", ctx.Err(), err)
		case <-time.After(20 * time.Millisecond):
		}
		last = err
	}
}

func (db *DB) Close() error {
	rerr := db.reader.Close()
	werr := db.writer.Close()
	if werr != nil {
		return werr
	}

	return rerr
}

func (db *DB) Path() string { return db.path }

func (db *DB) Ping(ctx context.Context) error {
	var one int
	if err := db.reader.QueryRowContext(ctx, "SELECT 1").Scan(&one); err != nil {
		return fmt.Errorf("ping database: %w", err)
	}

	return nil
}

type Querier interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

func (db *DB) Write(ctx context.Context, fn func(Querier) error) error {
	tx, err := db.writer.BeginTx(ctx, nil)
	if err != nil {
		// docs/implementation-rules/internal-store.md#connection-pools-and-the-write-lock
		db.countIfBusy(err)

		return fmt.Errorf("begin write transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	if err := fn(tx); err != nil {
		db.countIfBusy(err)

		return err
	}

	if err := tx.Commit(); err != nil {
		db.countIfBusy(err)

		return fmt.Errorf("commit write transaction: %w", err)
	}

	return nil
}

func (db *DB) countIfBusy(err error) {
	if IsBusy(err) {
		db.busyWrites.Add(1)
	}
}

// docs/implementation-rules/internal-store.md#connection-pools-and-the-write-lock
func sqliteCode(err error) (primary, full int, ok bool) {
	var serr *sqlitedrv.Error
	if !errors.As(err, &serr) {
		return 0, 0, false
	}
	code := serr.Code()

	return code & 0xff, code, true
}

// docs/implementation-rules/internal-store.md#connection-pools-and-the-write-lock
func IsBusyCode(err error) bool {
	primary, _, ok := sqliteCode(err)

	return ok && (primary == sqlite3.SQLITE_BUSY || primary == sqlite3.SQLITE_LOCKED)
}

func IsBusy(err error) bool {
	if err == nil {
		return false
	}
	if primary, _, ok := sqliteCode(err); ok {
		return primary == sqlite3.SQLITE_BUSY || primary == sqlite3.SQLITE_LOCKED
	}
	// docs/implementation-rules/internal-store.md#connection-pools-and-the-write-lock
	msg := strings.ToLower(err.Error())

	return strings.Contains(msg, "sqlite_busy") || strings.Contains(msg, "database is locked") ||
		strings.Contains(msg, "database table is locked")
}

func IsUniqueViolation(err error) bool {
	if err == nil {
		return false
	}
	if primary, full, ok := sqliteCode(err); ok {
		return full == sqlite3.SQLITE_CONSTRAINT_UNIQUE || full == sqlite3.SQLITE_CONSTRAINT_PRIMARYKEY ||
			(primary == sqlite3.SQLITE_CONSTRAINT && strings.Contains(err.Error(), "UNIQUE constraint failed"))
	}

	return strings.Contains(err.Error(), "UNIQUE constraint failed")
}

func (db *DB) BusyWrites() int64 { return db.busyWrites.Load() }

func (db *DB) FileBytes() int64 {
	var total int64
	for _, p := range []string{db.path, db.path + "-wal"} {
		if fi, err := os.Stat(p); err == nil {
			total += fi.Size()
		}
	}

	return total
}

// docs/implementation-rules/internal-store.md#connection-pools-and-the-write-lock
func (db *DB) Read(ctx context.Context, fn func(Querier) error) error {
	tx, err := db.reader.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return fmt.Errorf("begin read transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	return fn(tx)
}

func (db *DB) VacuumInto(ctx context.Context, dest string) error {
	if _, err := db.writer.ExecContext(ctx, `VACUUM INTO ?`, dest); err != nil {
		return fmt.Errorf("vacuum into %s: %w", dest, err)
	}

	return nil
}

func (db *DB) SchemaVersion(ctx context.Context) (int, error) {
	var v int
	if err := db.reader.QueryRowContext(ctx, "SELECT version FROM schema_version").Scan(&v); err != nil {
		return 0, fmt.Errorf("read schema version: %w", err)
	}

	return v, nil
}

func KnownSchemaVersion() (int, error) {
	migs, err := loadMigrations()
	if err != nil {
		return 0, err
	}
	if len(migs) == 0 {
		return 0, nil
	}

	return migs[len(migs)-1].version, nil
}

type migration struct {
	version int
	name    string
	sql     string
}

func loadMigrations() ([]migration, error) {
	entries, err := migrationsFS.ReadDir("migrations")
	if err != nil {
		return nil, fmt.Errorf("read embedded migrations: %w", err)
	}

	migs := make([]migration, 0, len(entries))
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".sql") {
			continue
		}
		num, _, ok := strings.Cut(e.Name(), "_")
		if !ok {
			return nil, fmt.Errorf("migration %s: expected NNN_name.sql", e.Name())
		}
		v, err := strconv.Atoi(num)
		if err != nil {
			return nil, fmt.Errorf("migration %s: %w", e.Name(), err)
		}
		body, err := migrationsFS.ReadFile(filepath.ToSlash(filepath.Join("migrations", e.Name())))
		if err != nil {
			return nil, fmt.Errorf("read migration %s: %w", e.Name(), err)
		}
		migs = append(migs, migration{version: v, name: e.Name(), sql: string(body)})
	}
	sort.Slice(migs, func(i, j int) bool { return migs[i].version < migs[j].version })

	for i, m := range migs {
		if m.version != i+1 {
			return nil, fmt.Errorf("migrations must be numbered consecutively from 001, got %s at position %d", m.name, i+1)
		}
	}

	return migs, nil
}

func (db *DB) migrate(ctx context.Context) error {
	current, err := db.bootstrap(ctx)
	if err != nil {
		return err
	}

	migs, err := loadMigrations()
	if err != nil {
		return err
	}
	known := 0
	if len(migs) > 0 {
		known = migs[len(migs)-1].version
	}
	if current > known {
		return fmt.Errorf("%w: database at version %d, binary knows %d", ErrSchemaTooNew, current, known)
	}

	for _, m := range migs {
		if m.version <= current {
			continue
		}
		if err := db.applyMigration(ctx, m, known); err != nil {
			return err
		}
	}

	return nil
}

// docs/implementation-rules/internal-store.md#opening-and-migrating
func (db *DB) bootstrap(ctx context.Context) (int, error) {
	if current, ok := db.stampedVersion(ctx); ok {
		return current, nil
	}

	tx, err := db.writer.BeginTx(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf("begin bootstrap of %s: %w", db.path, err)
	}
	defer func() { _ = tx.Rollback() }()

	if err := checkStamp(ctx, tx, db.path); err != nil {
		return 0, err
	}
	if _, err := tx.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS schema_version (version INTEGER NOT NULL)`); err != nil {
		return 0, fmt.Errorf("create schema_version: %w", err)
	}

	var current int
	err = tx.QueryRowContext(ctx, "SELECT version FROM schema_version").Scan(&current)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		if _, err := tx.ExecContext(ctx, "INSERT INTO schema_version (version) VALUES (0)"); err != nil {
			return 0, fmt.Errorf("initialize schema_version: %w", err)
		}
		current = 0
	case err != nil:
		return 0, fmt.Errorf("read schema version: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("commit bootstrap of %s: %w", db.path, err)
	}

	return current, nil
}

// docs/implementation-rules/internal-store.md#opening-and-migrating
func (db *DB) stampedVersion(ctx context.Context) (version int, ok bool) {
	var stamp int64
	if err := db.reader.QueryRowContext(ctx, "PRAGMA application_id").Scan(&stamp); err != nil || stamp != applicationID {
		return 0, false
	}
	if err := db.reader.QueryRowContext(ctx, "SELECT version FROM schema_version").Scan(&version); err != nil {
		return 0, false
	}

	return version, true
}

// docs/implementation-rules/internal-store.md#opening-and-migrating
func checkStamp(ctx context.Context, q Querier, path string) error {
	var stamp int64
	if err := q.QueryRowContext(ctx, "PRAGMA application_id").Scan(&stamp); err != nil {
		return fmt.Errorf("read application_id of %s: %w", path, err)
	}
	if stamp == applicationID {
		return nil
	}

	var objects int
	if err := q.QueryRowContext(ctx, "SELECT count(*) FROM sqlite_master").Scan(&objects); err != nil {
		return fmt.Errorf("inspect %s: %w", path, err)
	}
	if objects > 0 {
		return fmt.Errorf("%w: %s holds a schema but not this service's application_id stamp; "+
			"a database of the previous major version is not migrated, start with a new DATABASE_PATH",
			ErrForeignDatabase, path)
	}
	if _, err := q.ExecContext(ctx, "PRAGMA application_id = "+strconv.Itoa(applicationID)); err != nil {
		return fmt.Errorf("stamp %s: %w", path, err)
	}

	return nil
}

func (db *DB) applyMigration(ctx context.Context, m migration, known int) error {
	tx, err := db.writer.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin migration %s: %w", m.name, err)
	}
	defer func() { _ = tx.Rollback() }()

	// docs/implementation-rules/internal-store.md#opening-and-migrating
	var current int
	if err := tx.QueryRowContext(ctx, "SELECT version FROM schema_version").Scan(&current); err != nil {
		return fmt.Errorf("read schema version before %s: %w", m.name, err)
	}
	if current > known {
		return fmt.Errorf("%w: database at version %d, binary knows %d", ErrSchemaTooNew, current, known)
	}
	if current >= m.version {
		return nil
	}

	if _, err := tx.ExecContext(ctx, m.sql); err != nil {
		return fmt.Errorf("apply migration %s: %w", m.name, err)
	}
	if _, err := tx.ExecContext(ctx, "UPDATE schema_version SET version = ?", m.version); err != nil {
		return fmt.Errorf("record migration %s: %w", m.name, err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit migration %s: %w", m.name, err)
	}

	return nil
}
