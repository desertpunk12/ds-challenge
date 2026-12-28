package repositories

import (
	"bytes"
	"context"
	"database/sql"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"ds-test/internal/todo-api/db"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	_ "modernc.org/sqlite"
)

const migrationHelperEnv = "TODO_API_MIGRATION_HELPER"

func TestMigrationHelperProcess(t *testing.T) {
	mode := os.Getenv(migrationHelperEnv)
	if mode == "" {
		return
	}

	databasePath := os.Getenv("DATABASE_PATH")
	opts := db.DefaultOptions(databasePath)
	opts.RequireWAL = true
	ctx := context.Background()

	switch mode {
	case "migrate":
		if err := migrateWithDelay(ctx, opts, 250*time.Millisecond); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		os.Exit(0)
	case "hold-lock":
		lock, err := acquireMigrationLock(ctx, opts)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		if err := os.WriteFile(os.Getenv("READY_PATH"), []byte("ready"), 0o600); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		time.Sleep(time.Minute)
		_ = lock.release()
		os.Exit(0)
	}
}

func TestMigrateConcurrentProcessesSerializeMigrations(t *testing.T) {
	databasePath := filepath.Join(t.TempDir(), "todos.db")
	executable, err := os.Executable()
	require.NoError(t, err)

	commands := make([]*exec.Cmd, 0, 2)
	outputs := make([]*bytes.Buffer, 0, 2)
	for range 2 {
		cmd := exec.Command(executable, "-test.run=^TestMigrationHelperProcess$")
		cmd.Env = append(os.Environ(),
			migrationHelperEnv+"=migrate",
			"DATABASE_PATH="+databasePath,
		)
		output := &bytes.Buffer{}
		cmd.Stdout = output
		cmd.Stderr = output
		commands = append(commands, cmd)
		outputs = append(outputs, output)
		require.NoError(t, cmd.Start())
	}
	for i, cmd := range commands {
		require.NoError(t, cmd.Wait(), "migration process %d: %s", i, outputs[i].String())
	}

	sqlDB, err := sql.Open("sqlite", databasePath)
	require.NoError(t, err)
	defer sqlDB.Close()
	var version int
	var dirty bool
	require.NoError(t, sqlDB.QueryRow("SELECT version, dirty FROM schema_migrations").Scan(&version, &dirty))
	assert.Equal(t, 1, version)
	assert.False(t, dirty)
	var tableName string
	require.NoError(t, sqlDB.QueryRow("SELECT name FROM sqlite_master WHERE type='table' AND name='todos'").Scan(&tableName))
	assert.Equal(t, "todos", tableName)
	var journalMode string
	require.NoError(t, sqlDB.QueryRow("PRAGMA journal_mode").Scan(&journalMode))
	assert.Equal(t, "wal", journalMode)
}

func TestMigrationLockReleasedWhenProcessIsKilled(t *testing.T) {
	tempDir := t.TempDir()
	databasePath := filepath.Join(tempDir, "todos.db")
	readyPath := filepath.Join(tempDir, "lock-ready")
	executable, err := os.Executable()
	require.NoError(t, err)

	cmd := exec.Command(executable, "-test.run=^TestMigrationHelperProcess$")
	output := &bytes.Buffer{}
	cmd.Stdout = output
	cmd.Stderr = output
	cmd.Env = append(os.Environ(),
		migrationHelperEnv+"=hold-lock",
		"DATABASE_PATH="+databasePath,
		"READY_PATH="+readyPath,
	)
	require.NoError(t, cmd.Start())

	deadline := time.Now().Add(5 * time.Second)
	for {
		if _, err := os.Stat(readyPath); err == nil {
			break
		}
		if time.Now().After(deadline) {
			_ = cmd.Process.Kill()
			t.Fatalf("lock holder did not become ready: %s", output.String())
		}
		time.Sleep(20 * time.Millisecond)
	}
	contendCtx, contendCancel := context.WithTimeout(context.Background(), 2*time.Second)
	contendOpts := db.DefaultOptions(databasePath)
	contendOpts.BusyTimeoutMS = 100
	_, err = acquireMigrationLock(contendCtx, contendOpts)
	contendCancel()
	require.Error(t, err, "migration lock acquisition unexpectedly succeeded while child process held the lock")
	assert.True(t, db.IsBusy(err), "expected busy lock error, got %v", err)

	require.NoError(t, cmd.Process.Kill())
	_ = cmd.Wait()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	opts := db.DefaultOptions(databasePath)
	opts.RequireWAL = true
	require.NoError(t, Migrate(ctx, opts), "migration lock was not released after process termination")
}
