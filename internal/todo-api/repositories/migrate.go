package repositories

import (
	"context"
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"ds-test/internal/todo-api/db"

	"github.com/golang-migrate/migrate/v4"
	migratesqlite "github.com/golang-migrate/migrate/v4/database/sqlite"
	"github.com/golang-migrate/migrate/v4/source/iofs"
)

//go:embed migrations/*.sql
var migrationFiles embed.FS

type migrationLock struct {
	db   *sql.DB
	conn *sql.Conn
	tx   *sql.Tx
}

func Migrate(ctx context.Context, opts db.Options) error {
	return migrateWithDelay(ctx, opts, 0)
}

func migrateWithDelay(ctx context.Context, opts db.Options, holdLockFor time.Duration) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	// golang-migrate does not accept a context while applying a migration, so the
	// lock transaction must not be rolled back if the caller is canceled mid-run.
	migrationCtx := context.WithoutCancel(ctx)
	if db.IsMemoryDatabase(opts.Path) {
		return migrateDatabase(migrationCtx, opts)
	}

	lock, err := acquireMigrationLock(migrationCtx, opts)
	if err != nil {
		return err
	}
	if holdLockFor > 0 {
		timer := time.NewTimer(holdLockFor)
		select {
		case <-timer.C:
		case <-ctx.Done():
			timer.Stop()
			return errors.Join(ctx.Err(), lock.release())
		}
	}
	migrateErr := migrateDatabase(migrationCtx, opts)
	return errors.Join(migrateErr, lock.release())
}

func migrationLockPath(databasePath string) string {
	path := db.FilesystemPath(databasePath)
	dir := filepath.Dir(path)
	base := filepath.Base(path)
	ext := filepath.Ext(base)
	name := strings.TrimSuffix(base, ext)
	return filepath.Join(dir, name+".migrate.lock.db")
}

func acquireMigrationLock(ctx context.Context, opts db.Options) (*migrationLock, error) {
	lockPath := migrationLockPath(opts.Path)
	lockOpts := db.DefaultOptions(lockPath)
	lockOpts.JournalMode = "TRUNCATE"
	lockOpts.BusyTimeoutMS = opts.BusyTimeoutMS
	lockOpts.Synchronous = "FULL"
	lockOpts.ForeignKeys = false
	lockOpts.TempStore = "MEMORY"
	lockOpts.MaxOpenConns = 1
	lockOpts.MaxIdleConns = 1
	lockOpts.TxLock = "immediate"

	dsn, err := db.BuildDSN(lockOpts)
	if err != nil {
		return nil, fmt.Errorf("build migration lock dsn: %w", err)
	}
	lockDB, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open migration lock database: %w", err)
	}
	lockDB.SetMaxOpenConns(1)
	lockDB.SetMaxIdleConns(1)

	lock := &migrationLock{db: lockDB}
	if _, err := lockDB.ExecContext(ctx, `
		CREATE TABLE IF NOT EXISTS migration_lock (
			id INTEGER PRIMARY KEY CHECK (id = 1),
			created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
		);
		INSERT OR IGNORE INTO migration_lock (id) VALUES (1);
	`); err != nil {
		lockDB.Close()
		return nil, fmt.Errorf("initialize migration lock database: %w", err)
	}

	conn, err := lockDB.Conn(ctx)
	if err != nil {
		lockDB.Close()
		return nil, fmt.Errorf("acquire migration lock connection: %w", err)
	}
	lock.conn = conn
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		conn.Close()
		lockDB.Close()
		return nil, fmt.Errorf("acquire migration write lock: %w", err)
	}
	lock.tx = tx
	return lock, nil
}

func (l *migrationLock) release() error {
	return errors.Join(l.tx.Rollback(), l.conn.Close(), l.db.Close())
}

func migrateDatabase(ctx context.Context, opts db.Options) error {
	dsn, err := db.BuildDSN(opts)
	if err != nil {
		return fmt.Errorf("build migration database dsn: %w", err)
	}
	sqlDB, err := sql.Open("sqlite", dsn)
	if err != nil {
		return fmt.Errorf("open migration database: %w", err)
	}
	sqlDB.SetMaxOpenConns(1)
	sqlDB.SetMaxIdleConns(1)
	defer sqlDB.Close()

	if err := sqlDB.PingContext(ctx); err != nil {
		return fmt.Errorf("connect migration database: %w", err)
	}
	databaseDriver, err := migratesqlite.WithInstance(sqlDB, &migratesqlite.Config{})
	if err != nil {
		return fmt.Errorf("initialize migration database driver: %w", err)
	}
	sourceDriver, err := iofs.New(migrationFiles, "migrations")
	if err != nil {
		return fmt.Errorf("load embedded migrations: %w", err)
	}
	migration, err := migrate.NewWithInstance("iofs", sourceDriver, "sqlite", databaseDriver)
	if err != nil {
		return fmt.Errorf("initialize migrations: %w", err)
	}
	if err := migration.Up(); err != nil {
		if errors.Is(err, migrate.ErrNoChange) {
			return nil
		}
		return fmt.Errorf("apply migrations: %w", err)
	}
	return nil
}

func MigrationsComplete(ctx context.Context, database *sql.DB) (bool, error) {
	var version int
	var dirty int
	err := database.QueryRowContext(ctx, "SELECT version, dirty FROM schema_migrations LIMIT 1").Scan(&version, &dirty)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return version >= 1 && dirty == 0, nil
}
