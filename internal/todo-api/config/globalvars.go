package config

import "time"

var (
	HTTP_ADDR          = ":8080"
	IS_PROD            = false
	LOG_LEVEL          = "info"
	ALLOWED_ORIGINS    = ""
	DATABASE_URL       = "todos.db"
	DB_JOURNAL_MODE    = "WAL"
	DB_BUSY_TIMEOUT_MS = 5000
	DB_SYNCHRONOUS     = "FULL"
	DB_MAX_OPEN_CONNS  = 4
	DB_MAX_IDLE_CONNS  = 4
	RUN_MIGRATIONS     = true
	SHUTDOWN_TIMEOUT   = 20 * time.Second
)
