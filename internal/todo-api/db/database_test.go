package db_test

import (
	"context"
	"database/sql"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"ds-test/internal/todo-api/db"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	_ "modernc.org/sqlite"
)

func TestBuildDSNIncludesSQLiteSettings(t *testing.T) {
	opts := db.DefaultOptions("data/todos.db")
	dsn, err := db.BuildDSN(opts)
	require.NoError(t, err)
	require.True(t, strings.HasPrefix(dsn, "file:data/todos.db?"))

	_, rawQuery, _ := strings.Cut(dsn, "?")
	values, err := url.ParseQuery(rawQuery)
	require.NoError(t, err)
	assert.Equal(t, "WAL", values.Get("_journal_mode"))
	assert.Equal(t, "5000", values.Get("_busy_timeout"))
	assert.Equal(t, "FULL", values.Get("_synchronous"))
	assert.Equal(t, "1", values.Get("_foreign_keys"))
	assert.Contains(t, values["_pragma"], "temp_store(MEMORY)")
}

func TestBuildDSNRemovesManagedPragmasAliases(t *testing.T) {
	opts := db.DefaultOptions("data/todos.db?_journal=DELETE&_sync=OFF&_fk=off&_timeout=1")
	dsn, err := db.BuildDSN(opts)
	require.NoError(t, err)

	_, rawQuery, _ := strings.Cut(dsn, "?")
	values, err := url.ParseQuery(rawQuery)
	require.NoError(t, err)
	assert.NotContains(t, values, "_journal")
	assert.NotContains(t, values, "_sync")
	assert.NotContains(t, values, "_fk")
	assert.NotContains(t, values, "_timeout")
	assert.Equal(t, "WAL", values.Get("_journal_mode"))
	assert.Equal(t, "FULL", values.Get("_synchronous"))
	assert.Equal(t, "1", values.Get("_foreign_keys"))
	assert.Equal(t, "5000", values.Get("_busy_timeout"))
}

func TestBuildDSNRemovesManagedLegacyPragmas(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "todos.db")
	opts := db.DefaultOptions(path + "?_pragma=busy_timeout(1)&_pragma=journal_mode(DELETE)&_pragma=cache_size(10)")
	dsn, err := db.BuildDSN(opts)
	require.NoError(t, err)

	_, rawQuery, _ := strings.Cut(dsn, "?")
	values, err := url.ParseQuery(rawQuery)
	require.NoError(t, err)
	assert.Contains(t, values["_pragma"], "cache_size(10)")
	for _, pragma := range values["_pragma"] {
		assert.NotContains(t, strings.ToLower(pragma), "busy_timeout")
		assert.NotContains(t, strings.ToLower(pragma), "journal_mode")
	}

	pool, err := db.NewWithOptions(ctx, opts)
	require.NoError(t, err)
	defer pool.Close()
	info, err := db.GetRuntimeInfo(ctx, pool)
	require.NoError(t, err)
	assert.Equal(t, "wal", info.JournalMode)
	assert.Equal(t, "5000", info.BusyTimeout)
}

func TestFileDatabasePragmasAreEffectiveOnEveryPooledConnection(t *testing.T) {
	ctx := context.Background()
	opts := db.DefaultOptions(filepath.Join(t.TempDir(), "todos.db"))
	pool, err := db.NewWithOptions(ctx, opts)
	require.NoError(t, err)
	defer pool.Close()

	connections := make([]*sql.Conn, 0, opts.MaxOpenConns)
	for range opts.MaxOpenConns {
		conn, err := pool.Conn(ctx)
		require.NoError(t, err)
		connections = append(connections, conn)
	}

	for _, conn := range connections {
		for name, expected := range map[string]string{
			"journal_mode": "wal",
			"busy_timeout": "5000",
			"synchronous":  "2",
			"foreign_keys": "1",
			"temp_store":   "2",
		} {
			var actual string
			require.NoError(t, conn.QueryRowContext(ctx, "PRAGMA "+name).Scan(&actual))
			assert.Equal(t, expected, actual, name)
		}
	}

	for _, conn := range connections {
		require.NoError(t, conn.Close())
	}

	info, err := db.GetRuntimeInfo(ctx, pool)
	require.NoError(t, err)
	assert.Equal(t, "wal", info.JournalMode)
	assert.Equal(t, "5000", info.BusyTimeout)
	assert.Equal(t, "2", info.Synchronous)
}

func TestFilesystemPathHandlesFileURIs(t *testing.T) {
	for input, expected := range map[string]string{
		"todos.db":                           "todos.db",
		"file:data/todos.db":                 "data/todos.db",
		"file:data%20dir/todos.db":           "data dir/todos.db",
		"file:/data/todos.db":                "/data/todos.db",
		"file:///data/todos.db":              "/data/todos.db",
		"file://localhost/data/todos.db":     "/data/todos.db",
		"file://localhost/data/todos.db?x=1": "/data/todos.db",
	} {
		assert.Equal(t, expected, db.FilesystemPath(input), input)
	}
}

func TestIsBusyDetectsCrossConnectionWriteLock(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	path := filepath.Join(t.TempDir(), "todos.db")

	lockOpts := db.DefaultOptions(path)
	lockOpts.BusyTimeoutMS = 50
	lockOpts.TxLock = "immediate"
	lockDSN, err := db.BuildDSN(lockOpts)
	require.NoError(t, err)
	first, err := sql.Open("sqlite", lockDSN)
	require.NoError(t, err)
	defer first.Close()
	first.SetMaxOpenConns(1)
	_, err = first.ExecContext(ctx, "CREATE TABLE items (id TEXT PRIMARY KEY)")
	require.NoError(t, err)
	tx, err := first.BeginTx(ctx, nil)
	require.NoError(t, err)
	defer tx.Rollback()

	writeOpts := db.DefaultOptions(path)
	writeOpts.BusyTimeoutMS = 50
	writeDSN, err := db.BuildDSN(writeOpts)
	require.NoError(t, err)
	second, err := sql.Open("sqlite", writeDSN)
	require.NoError(t, err)
	defer second.Close()
	second.SetMaxOpenConns(1)

	_, err = second.ExecContext(ctx, "INSERT INTO items (id) VALUES ('locked')")
	require.Error(t, err)
	assert.True(t, db.IsBusy(err), "expected SQLITE_BUSY or SQLITE_LOCKED, got %v", err)
}

func TestConnectionHookRejectsPragmaThatDidNotTakeEffect(t *testing.T) {
	sqlDB, err := sql.Open("sqlite", ":memory:?_journal_mode=WAL")
	require.NoError(t, err)
	defer sqlDB.Close()

	err = sqlDB.Ping()
	require.Error(t, err)
	assert.Contains(t, err.Error(), "journal_mode")
}
