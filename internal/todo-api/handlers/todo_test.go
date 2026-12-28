package handlers_test

import (
	"bytes"
	"compress/gzip"
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"ds-test/internal/todo-api/db"
	"ds-test/internal/todo-api/repositories"
	"ds-test/internal/todo-api/routes"

	"github.com/gofiber/fiber/v3"
	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func setupApp(t *testing.T) *fiber.App {
	t.Helper()
	log := zerolog.New(io.Discard)
	opts := db.DefaultOptions(":memory:")
	opts.Schema = repositories.InitSchema
	pool, err := db.NewWithOptions(context.Background(), opts)
	require.NoError(t, err)
	t.Cleanup(func() {
		require.NoError(t, pool.Close())
	})

	repo := repositories.New(pool)
	app := fiber.New()
	routes.SetupRoutes(app, &log, repo, pool)
	return app
}

func performRequest(app *fiber.App, method, path string, body []byte) (int, []byte) {
	req := httptest.NewRequest(method, path, bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	resp, err := app.Test(req)
	if err != nil {
		return 0, nil
	}
	defer resp.Body.Close()
	respBody, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, respBody
}

func createTodo(t *testing.T, app *fiber.App, title string) repositories.Todo {
	t.Helper()
	body, err := json.Marshal(map[string]any{"title": title, "completed": false})
	require.NoError(t, err)
	status, respBody := performRequest(app, "POST", "/todos", body)
	require.Equal(t, 201, status)
	var todo repositories.Todo
	require.NoError(t, json.Unmarshal(respBody, &todo))
	return todo
}

func TestCreateTodo_Success(t *testing.T) {
	app := setupApp(t)
	todo := createTodo(t, app, "Buy milk")

	assert.NotEmpty(t, todo.ID)
	assert.Equal(t, "Buy milk", todo.Title)
	assert.False(t, todo.Completed)
}

func TestCreateTodo_MissingTitle(t *testing.T) {
	app := setupApp(t)
	status, _ := performRequest(app, "POST", "/todos", []byte(`{"completed":false}`))

	assert.Equal(t, 400, status)
}

func TestCreateTodo_RejectsInvalidUTF8(t *testing.T) {
	app := setupApp(t)
	body := []byte{'{', '"', 't', 'i', 't', 'l', 'e', '"', ':', '"', 0xff, '"', '}'}
	status, _ := performRequest(app, "POST", "/todos", body)

	assert.Equal(t, 400, status)
}

func TestUpdateTodo_RejectsInvalidUTF8(t *testing.T) {
	app := setupApp(t)
	created := createTodo(t, app, "Buy milk")
	body := []byte{'{', '"', 't', 'i', 't', 'l', 'e', '"', ':', '"', 0xff, '"', '}'}
	status, _ := performRequest(app, "PUT", "/todos/"+created.ID, body)

	assert.Equal(t, 400, status)
}

func TestCreateTodo_RejectsTooLongTitle(t *testing.T) {
	app := setupApp(t)
	body, err := json.Marshal(map[string]string{"title": strings.Repeat("a", 501)})
	require.NoError(t, err)
	status, _ := performRequest(app, "POST", "/todos", body)

	assert.Equal(t, 400, status)
}

func TestUpdateTodo_RejectsTooLongTitle(t *testing.T) {
	app := setupApp(t)
	created := createTodo(t, app, "Buy milk")
	body, err := json.Marshal(map[string]string{"title": strings.Repeat("a", 501)})
	require.NoError(t, err)
	status, _ := performRequest(app, "PUT", "/todos/"+created.ID, body)

	assert.Equal(t, 400, status)
}

func TestGetTodos_ReturnsCreatedItems(t *testing.T) {
	app := setupApp(t)
	created := createTodo(t, app, "Buy milk")

	status, body := performRequest(app, "GET", "/todos", nil)
	require.Equal(t, 200, status)
	var todos []repositories.Todo
	require.NoError(t, json.Unmarshal(body, &todos))

	require.Len(t, todos, 1)
	assert.Equal(t, created.ID, todos[0].ID)
	assert.Equal(t, created.Title, todos[0].Title)
}

func TestUpdateTodo_Success(t *testing.T) {
	app := setupApp(t)
	created := createTodo(t, app, "Buy milk")

	status, body := performRequest(app, "PUT", "/todos/"+created.ID, []byte(`{"title":"Buy bread","completed":true}`))
	require.Equal(t, 200, status)
	var todo repositories.Todo
	require.NoError(t, json.Unmarshal(body, &todo))

	assert.Equal(t, created.ID, todo.ID)
	assert.Equal(t, "Buy bread", todo.Title)
	assert.True(t, todo.Completed)
}

func TestUpdateTodo_NotFound(t *testing.T) {
	app := setupApp(t)
	status, _ := performRequest(app, "PUT", "/todos/missing", []byte(`{"completed":true}`))

	assert.Equal(t, 404, status)
}

func TestUpdateTodo_PartialUpdatesPreserveOtherFields(t *testing.T) {
	app := setupApp(t)
	created := createTodo(t, app, "Buy milk")

	status, _ := performRequest(app, "PUT", "/todos/"+created.ID, []byte(`{"title":"Buy bread"}`))
	require.Equal(t, 200, status)
	status, body := performRequest(app, "PUT", "/todos/"+created.ID, []byte(`{"completed":true}`))
	require.Equal(t, 200, status)
	var todo repositories.Todo
	require.NoError(t, json.Unmarshal(body, &todo))

	assert.Equal(t, "Buy bread", todo.Title)
	assert.True(t, todo.Completed)
}

func TestDeleteTodo_Success(t *testing.T) {
	app := setupApp(t)
	created := createTodo(t, app, "Buy milk")

	status, _ := performRequest(app, "DELETE", "/todos/"+created.ID, nil)
	assert.Equal(t, 204, status)

	status, body := performRequest(app, "GET", "/todos", nil)
	require.Equal(t, 200, status)
	var todos []repositories.Todo
	require.NoError(t, json.Unmarshal(body, &todos))
	assert.Empty(t, todos)
}

func TestDeleteTodo_NotFound(t *testing.T) {
	app := setupApp(t)
	status, _ := performRequest(app, "DELETE", "/todos/missing", nil)

	assert.Equal(t, 404, status)
}

func TestCreateTodo_RepeatedContentEncodingReturns415(t *testing.T) {
	app := setupApp(t)
	var compressed bytes.Buffer
	writer := gzip.NewWriter(&compressed)
	_, err := writer.Write([]byte(`{"title":"Buy milk"}`))
	require.NoError(t, err)
	require.NoError(t, writer.Close())

	req := httptest.NewRequest("POST", "/todos", bytes.NewReader(compressed.Bytes()))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Add("Content-Encoding", "identity")
	req.Header.Add("Content-Encoding", "gzip")
	resp, err := app.Test(req)
	require.NoError(t, err)
	defer resp.Body.Close()

	assert.Equal(t, 415, resp.StatusCode)
}

func TestTodoHandlers_UnsupportedMediaTypesReturn415(t *testing.T) {
	app := setupApp(t)
	tests := []struct {
		name            string
		method          string
		path            string
		contentType     string
		contentEncoding string
		body            []byte
	}{
		{name: "create cbor", method: "POST", path: "/todos", contentType: "application/cbor", body: []byte{0xa1}},
		{name: "update cbor", method: "PUT", path: "/todos/missing", contentType: "application/cbor", body: []byte{0xa1}},
		{name: "json declared as text", method: "POST", path: "/todos", contentType: "text/plain", body: []byte(`{"title":"Buy milk"}`)},
		{name: "gzip encoded json", method: "POST", path: "/todos", contentType: "application/json", contentEncoding: "gzip", body: []byte{0x1f, 0x8b}},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(tc.method, tc.path, bytes.NewReader(tc.body))
			req.Header.Set("Content-Type", tc.contentType)
			if tc.contentEncoding != "" {
				req.Header.Set("Content-Encoding", tc.contentEncoding)
			}
			resp, err := app.Test(req)
			require.NoError(t, err)
			defer resp.Body.Close()

			assert.Equal(t, 415, resp.StatusCode)
		})
	}
}

func TestCreateTodoBusyDatabaseReturns503(t *testing.T) {
	ctx := context.Background()
	databasePath := filepath.Join(t.TempDir(), "todos.db")
	opts := db.DefaultOptions(databasePath)
	opts.BusyTimeoutMS = 50
	opts.RequireWAL = true
	require.NoError(t, repositories.Migrate(ctx, opts))
	pool, err := db.NewWithOptions(ctx, opts)
	require.NoError(t, err)
	defer pool.Close()

	lockOpts := opts
	lockOpts.TxLock = "immediate"
	lockDSN, err := db.BuildDSN(lockOpts)
	require.NoError(t, err)
	lockDB, err := sql.Open("sqlite", lockDSN)
	require.NoError(t, err)
	defer lockDB.Close()
	lockDB.SetMaxOpenConns(1)
	lockTx, err := lockDB.BeginTx(ctx, nil)
	require.NoError(t, err)
	defer lockTx.Rollback()

	log := zerolog.New(io.Discard)
	repo := repositories.New(pool)
	app := fiber.New()
	routes.SetupRoutes(app, &log, repo, pool)
	body, err := json.Marshal(map[string]any{"title": "locked", "completed": false})
	require.NoError(t, err)
	req := httptest.NewRequest("POST", "/todos", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	resp, err := app.Test(req)
	require.NoError(t, err)
	defer resp.Body.Close()

	assert.Equal(t, 503, resp.StatusCode)
	assert.Equal(t, "1", resp.Header.Get("Retry-After"))
}
