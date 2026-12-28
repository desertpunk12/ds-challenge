package db

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"io"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	sqlite "modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"
)

type Options struct {
	Path          string
	JournalMode   string
	BusyTimeoutMS int
	Synchronous   string
	ForeignKeys   bool
	TempStore     string
	MaxOpenConns  int
	MaxIdleConns  int
	TxLock        string
	RequireWAL    bool
	Schema        string
}

type RuntimeInfo struct {
	SQLiteVersion string
	JournalMode   string
	BusyTimeout   string
	Synchronous   string
	ForeignKeys   string
	TempStore     string
}

func DefaultOptions(path string) Options {
	return Options{
		Path:          path,
		JournalMode:   "WAL",
		BusyTimeoutMS: 5000,
		Synchronous:   "FULL",
		ForeignKeys:   true,
		TempStore:     "MEMORY",
		MaxOpenConns:  4,
		MaxIdleConns:  4,
	}
}

func NewWithOptions(ctx context.Context, opts Options) (*sql.DB, error) {
	dsn, err := BuildDSN(opts)
	if err != nil {
		return nil, err
	}

	pool, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("unable to open sqlite database: %w", err)
	}
	maxOpen := opts.MaxOpenConns
	if IsMemoryDatabase(opts.Path) {
		maxOpen = 1
	}
	pool.SetMaxOpenConns(maxOpen)
	pool.SetMaxIdleConns(min(opts.MaxIdleConns, maxOpen))

	if err := pool.PingContext(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("unable to ping database: %w", err)
	}
	if opts.Schema != "" {
		if _, err := pool.ExecContext(ctx, opts.Schema); err != nil {
			pool.Close()
			return nil, fmt.Errorf("unable to initialize schema: %w", err)
		}
	}

	return pool, nil
}

func BuildDSN(opts Options) (string, error) {
	if strings.TrimSpace(opts.Path) == "" {
		return "", fmt.Errorf("database url is required")
	}
	if err := validateOptions(&opts); err != nil {
		return "", err
	}

	base, rawQuery, _ := strings.Cut(opts.Path, "?")
	if !strings.HasPrefix(base, "file:") && !IsMemoryDatabase(base) {
		escaped := strings.ReplaceAll(url.PathEscape(base), "%2F", "/")
		if strings.HasPrefix(escaped, "/") {
			base = "file://" + escaped
		} else {
			base = "file:" + escaped
		}
	}

	values, err := url.ParseQuery(rawQuery)
	if err != nil {
		return "", fmt.Errorf("parse database url query: %w", err)
	}
	for _, alias := range []string{"_timeout", "_fk", "_journal", "_sync"} {
		values.Del(alias)
	}
	values.Set("_busy_timeout", strconv.Itoa(opts.BusyTimeoutMS))
	values.Set("_foreign_keys", boolString(opts.ForeignKeys))
	values.Set("_journal_mode", opts.JournalMode)
	values.Set("_synchronous", opts.Synchronous)
	setManagedPragmas(values, opts.TempStore)
	if opts.TxLock != "" {
		values.Set("_txlock", strings.ToLower(opts.TxLock))
	}

	if encoded := values.Encode(); encoded != "" {
		return base + "?" + encoded, nil
	}
	return base, nil
}

func validateOptions(opts *Options) error {
	opts.JournalMode = strings.ToUpper(strings.TrimSpace(opts.JournalMode))
	opts.Synchronous = strings.ToUpper(strings.TrimSpace(opts.Synchronous))
	opts.TempStore = strings.ToUpper(strings.TrimSpace(opts.TempStore))
	if IsMemoryDatabase(opts.Path) && opts.JournalMode == "WAL" {
		opts.JournalMode = "MEMORY"
	}
	if opts.RequireWAL && opts.JournalMode != "WAL" {
		return fmt.Errorf("journal mode must be WAL")
	}
	if !oneOf(opts.JournalMode, "DELETE", "TRUNCATE", "PERSIST", "MEMORY", "WAL", "OFF") {
		return fmt.Errorf("invalid sqlite journal mode %q", opts.JournalMode)
	}
	if opts.BusyTimeoutMS < 0 {
		return fmt.Errorf("sqlite busy timeout must not be negative")
	}
	if !oneOf(opts.Synchronous, "OFF", "NORMAL", "FULL", "EXTRA", "0", "1", "2", "3") {
		return fmt.Errorf("invalid sqlite synchronous mode %q", opts.Synchronous)
	}
	if !oneOf(opts.TempStore, "DEFAULT", "FILE", "MEMORY", "0", "1", "2") {
		return fmt.Errorf("invalid sqlite temp store %q", opts.TempStore)
	}
	if opts.MaxOpenConns < 1 {
		return fmt.Errorf("sqlite max open connections must be at least 1")
	}
	if opts.MaxIdleConns < 0 {
		return fmt.Errorf("sqlite max idle connections must not be negative")
	}
	return nil
}

func oneOf(value string, allowed ...string) bool {
	for _, candidate := range allowed {
		if value == candidate {
			return true
		}
	}
	return false
}

func boolString(value bool) string {
	if value {
		return "1"
	}
	return "0"
}

var managedPragmaPattern = regexp.MustCompile(`(?i)^\s*(?:main\s*\.\s*)?(?:busy_timeout|foreign_keys|journal_mode|synchronous|temp_store)\b`)

func setManagedPragmas(values url.Values, tempStore string) {
	kept := make([]string, 0, len(values["_pragma"])+1)
	for _, pragma := range values["_pragma"] {
		if !managedPragmaPattern.MatchString(pragma) {
			kept = append(kept, pragma)
		}
	}
	values["_pragma"] = append(kept, "temp_store("+tempStore+")")
}

func IsMemoryDatabase(path string) bool {
	base, _, _ := strings.Cut(path, "?")
	return base == ":memory:" || strings.HasPrefix(base, "file::memory:")
}

func FilesystemPath(databasePath string) string {
	base, _, _ := strings.Cut(databasePath, "?")
	if !strings.HasPrefix(base, "file:") {
		return base
	}
	parsed, err := url.Parse(base)
	if err != nil {
		return strings.TrimPrefix(base, "file:")
	}
	path := parsed.Path
	if parsed.Opaque != "" {
		path = parsed.Opaque
	}
	if unescaped, err := url.PathUnescape(path); err == nil {
		path = unescaped
	}
	return path
}

func IsBusy(err error) bool {
	var sqliteErr *sqlite.Error
	if !errors.As(err, &sqliteErr) {
		return false
	}
	primaryCode := sqliteErr.Code() & 0xff
	return primaryCode == sqlite3.SQLITE_BUSY || primaryCode == sqlite3.SQLITE_LOCKED
}

func GetRuntimeInfo(ctx context.Context, pool *sql.DB) (RuntimeInfo, error) {
	var info RuntimeInfo
	if err := pool.QueryRowContext(ctx, "SELECT sqlite_version()").Scan(&info.SQLiteVersion); err != nil {
		return info, fmt.Errorf("query sqlite version: %w", err)
	}
	var err error
	if info.JournalMode, err = queryPragma(ctx, pool, "journal_mode"); err != nil {
		return info, err
	}
	if info.BusyTimeout, err = queryPragma(ctx, pool, "busy_timeout"); err != nil {
		return info, err
	}
	if info.Synchronous, err = queryPragma(ctx, pool, "synchronous"); err != nil {
		return info, err
	}
	if info.ForeignKeys, err = queryPragma(ctx, pool, "foreign_keys"); err != nil {
		return info, err
	}
	if info.TempStore, err = queryPragma(ctx, pool, "temp_store"); err != nil {
		return info, err
	}
	return info, nil
}

func queryPragma(ctx context.Context, pool *sql.DB, name string) (string, error) {
	var value any
	if err := pool.QueryRowContext(ctx, "PRAGMA "+name).Scan(&value); err != nil {
		return "", fmt.Errorf("query pragma %s: %w", name, err)
	}
	return fmt.Sprint(value), nil
}

func init() {
	sqlite.StrictPragmas(true)
	sqlite.RegisterConnectionHook(verifyConnectionPragmas)
}

var tempStorePragmaPattern = regexp.MustCompile(`(?i)^\s*temp_store\s*(?:\(\s*([^)]+?)\s*\)|=\s*([^\s]+))\s*$`)

func verifyConnectionPragmas(conn sqlite.ExecQuerierContext, dsn string) error {
	_, rawQuery, ok := strings.Cut(dsn, "?")
	if !ok {
		return nil
	}
	values, err := url.ParseQuery(rawQuery)
	if err != nil {
		return fmt.Errorf("parse sqlite dsn query: %w", err)
	}

	if expected := firstValue(values, "_journal", "_journal_mode"); expected != "" {
		if err := verifyStringPragma(conn, "journal_mode", expected); err != nil {
			return err
		}
	}
	if expected := firstValue(values, "_timeout", "_busy_timeout"); expected != "" {
		if err := verifyNumericPragma(conn, "busy_timeout", expected, nil); err != nil {
			return err
		}
	}
	if expected := firstValue(values, "_sync", "_synchronous"); expected != "" {
		if err := verifyNumericPragma(conn, "synchronous", expected, map[string]string{
			"OFF": "0", "NORMAL": "1", "FULL": "2", "EXTRA": "3",
		}); err != nil {
			return err
		}
	}
	if expected := firstValue(values, "_fk", "_foreign_keys"); expected != "" {
		if err := verifyNumericPragma(conn, "foreign_keys", expected, map[string]string{
			"FALSE": "0", "NO": "0", "OFF": "0", "TRUE": "1", "YES": "1", "ON": "1",
		}); err != nil {
			return err
		}
	}
	for _, pragma := range values["_pragma"] {
		match := tempStorePragmaPattern.FindStringSubmatch(pragma)
		if match == nil {
			continue
		}
		expected := match[1]
		if expected == "" {
			expected = match[2]
		}
		if err := verifyNumericPragma(conn, "temp_store", expected, map[string]string{
			"DEFAULT": "0", "FILE": "1", "MEMORY": "2",
		}); err != nil {
			return err
		}
	}
	return nil
}

func firstValue(values url.Values, keys ...string) string {
	for _, key := range keys {
		if list, ok := values[key]; ok && len(list) > 0 {
			return list[len(list)-1]
		}
	}
	return ""
}

func verifyStringPragma(conn sqlite.ExecQuerierContext, name, expected string) error {
	actual, err := queryDriverPragma(conn, name)
	if err != nil {
		return err
	}
	if !strings.EqualFold(actual, expected) {
		return fmt.Errorf("PRAGMA %s is %q, want %q", name, actual, expected)
	}
	return nil
}

func verifyNumericPragma(conn sqlite.ExecQuerierContext, name, expected string, names map[string]string) error {
	actual, err := queryDriverPragma(conn, name)
	if err != nil {
		return err
	}
	normalized := strings.ToUpper(strings.TrimSpace(expected))
	if names != nil {
		if numeric, ok := names[normalized]; ok {
			normalized = numeric
		}
	}
	expectedNumber, err := strconv.ParseInt(normalized, 10, 64)
	if err != nil {
		return fmt.Errorf("invalid expected PRAGMA %s value %q", name, expected)
	}
	actualNumber, err := strconv.ParseInt(actual, 10, 64)
	if err != nil {
		return fmt.Errorf("PRAGMA %s returned non-numeric value %q", name, actual)
	}
	if actualNumber != expectedNumber {
		return fmt.Errorf("PRAGMA %s is %d, want %d", name, actualNumber, expectedNumber)
	}
	return nil
}

func queryDriverPragma(conn sqlite.ExecQuerierContext, name string) (string, error) {
	rows, err := conn.QueryContext(context.Background(), "PRAGMA "+name, nil)
	if err != nil {
		return "", fmt.Errorf("query PRAGMA %s: %w", name, err)
	}
	defer rows.Close()

	columns := rows.Columns()
	if len(columns) == 0 {
		return "", fmt.Errorf("PRAGMA %s returned no columns", name)
	}
	values := make([]driver.Value, len(columns))
	if err := rows.Next(values); err != nil {
		if err == io.EOF {
			return "", fmt.Errorf("PRAGMA %s returned no rows", name)
		}
		return "", fmt.Errorf("read PRAGMA %s: %w", name, err)
	}
	return fmt.Sprint(values[0]), nil
}
