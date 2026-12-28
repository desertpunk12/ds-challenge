package config

import "ds-test/internal/todo-api/db"

func DatabaseOptions() db.Options {
	return db.Options{
		Path:          DATABASE_URL,
		JournalMode:   DB_JOURNAL_MODE,
		BusyTimeoutMS: DB_BUSY_TIMEOUT_MS,
		Synchronous:   DB_SYNCHRONOUS,
		ForeignKeys:   true,
		TempStore:     "MEMORY",
		MaxOpenConns:  DB_MAX_OPEN_CONNS,
		MaxIdleConns:  DB_MAX_IDLE_CONNS,
		RequireWAL:    true,
	}
}
