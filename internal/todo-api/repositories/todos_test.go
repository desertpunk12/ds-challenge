package repositories_test

import (
	"context"
	"database/sql"
	"testing"

	"ds-test/internal/todo-api/db"
	"ds-test/internal/todo-api/repositories"

	"github.com/stretchr/testify/require"
)

func TestCreateTodo_EnforcesStorageLimit(t *testing.T) {
	opts := db.DefaultOptions(":memory:")
	opts.Schema = repositories.InitSchema
	pool, err := db.NewWithOptions(context.Background(), opts)
	require.NoError(t, err)
	defer pool.Close()

	repo := repositories.New(pool)
	_, err = repo.CreateTodo(context.Background(), repositories.CreateTodoParams{
		ID:        "test-id",
		Title:     "Test",
		Completed: false,
		MaxTodos:  0,
	})

	require.ErrorIs(t, err, sql.ErrNoRows)
}
