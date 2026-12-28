package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/joho/godotenv"
)

func LoadAllConfig() error {
	if err := loadEnvFile(); err != nil {
		return fmt.Errorf("load env file: %w", err)
	}

	setString(&HTTP_ADDR, "HTTP_ADDR")
	setString(&LOG_LEVEL, "LOG_LEVEL")
	setString(&DATABASE_URL, "DATABASE_URL")
	setString(&DB_JOURNAL_MODE, "DB_JOURNAL_MODE")
	setString(&DB_SYNCHRONOUS, "DB_SYNCHRONOUS")
	if err := setInt(&DB_BUSY_TIMEOUT_MS, "DB_BUSY_TIMEOUT_MS"); err != nil {
		return err
	}
	if err := setInt(&DB_MAX_OPEN_CONNS, "DB_MAX_OPEN_CONNS"); err != nil {
		return err
	}
	if err := setInt(&DB_MAX_IDLE_CONNS, "DB_MAX_IDLE_CONNS"); err != nil {
		return err
	}
	if err := setBool(&RUN_MIGRATIONS, "RUN_MIGRATIONS"); err != nil {
		return err
	}
	if err := setDuration(&SHUTDOWN_TIMEOUT, "SHUTDOWN_TIMEOUT"); err != nil {
		return err
	}
	IS_PROD = os.Getenv("IS_PROD") == "true"
	ALLOWED_ORIGINS = os.Getenv("ALLOWED_ORIGINS")
	if IS_PROD {
		for _, origin := range strings.Split(ALLOWED_ORIGINS, ",") {
			if strings.Contains(strings.TrimSpace(origin), "*") {
				return fmt.Errorf("ALLOWED_ORIGINS must not contain a wildcard in production environment")
			}
		}
	}
	return nil
}

func loadEnvFile() error {
	paths := []string{".env", "cmd/todo-api/.env"}
	for _, path := range paths {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			if err := godotenv.Load(path); err != nil {
				return err
			}
			return nil
		}
	}
	return nil
}

func setString(target *string, name string) {
	if value := os.Getenv(name); value != "" {
		*target = value
	}
}

func setInt(target *int, name string) error {
	value := os.Getenv(name)
	if value == "" {
		return nil
	}
	parsed, err := strconv.Atoi(value)
	if err != nil {
		return fmt.Errorf("%s must be an integer: %w", name, err)
	}
	*target = parsed
	return nil
}

func setBool(target *bool, name string) error {
	value := os.Getenv(name)
	if value == "" {
		return nil
	}
	parsed, err := strconv.ParseBool(value)
	if err != nil {
		return fmt.Errorf("%s must be a boolean: %w", name, err)
	}
	*target = parsed
	return nil
}

func setDuration(target *time.Duration, name string) error {
	value := os.Getenv(name)
	if value == "" {
		return nil
	}
	parsed, err := time.ParseDuration(value)
	if err != nil {
		seconds, secondsErr := strconv.Atoi(value)
		if secondsErr != nil {
			return fmt.Errorf("%s must be a duration or seconds: %w", name, err)
		}
		parsed = time.Duration(seconds) * time.Second
	}
	*target = parsed
	return nil
}
