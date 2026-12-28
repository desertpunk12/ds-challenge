package integration

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"ds-test/internal/todo-api/db"
	"ds-test/internal/todo-api/repositories"
	"ds-test/internal/todo-api/routes"

	"github.com/gofiber/fiber/v3"
	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	_ "modernc.org/sqlite"
)

const applicationHelperEnv = "TODO_API_APPLICATION_HELPER"

type todoResponse struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	Completed bool   `json:"completed"`
}

func TestApplicationHelperProcess(t *testing.T) {
	if os.Getenv(applicationHelperEnv) == "" {
		return
	}
	if err := runApplicationProcess(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	os.Exit(0)
}

func runApplicationProcess() error {
	opts := db.DefaultOptions(os.Getenv("DATABASE_PATH"))
	opts.RequireWAL = true
	ctx := context.Background()
	if err := repositories.Migrate(ctx, opts); err != nil {
		return err
	}
	pool, err := db.NewWithOptions(ctx, opts)
	if err != nil {
		return err
	}
	repo := repositories.New(pool)
	log := zerolog.New(io.Discard)
	app := fiber.New(fiber.Config{
		ReadTimeout:  5 * time.Second,
		WriteTimeout: 5 * time.Second,
		IdleTimeout:  5 * time.Second,
	})
	routes.SetupRoutes(app, &log, repo, pool)
	return app.Listen(os.Getenv("HTTP_ADDR"), fiber.ListenConfig{ListenerNetwork: fiber.NetworkTCP})
}

func TestIndependentApplicationProcessesConcurrentCRUD(t *testing.T) {
	tempDir := t.TempDir()
	databasePath := filepath.Join(tempDir, "todos.db")
	executable, err := os.Executable()
	require.NoError(t, err)

	type child struct {
		cmd    *exec.Cmd
		output *bytes.Buffer
		url    string
	}
	children := make([]child, 0, 2)
	for range 2 {
		addr := reserveAddress(t)
		cmd := exec.Command(executable, "-test.run=^TestApplicationHelperProcess$")
		output := &bytes.Buffer{}
		cmd.Stdout = output
		cmd.Stderr = output
		cmd.Env = append(os.Environ(),
			applicationHelperEnv+"=1",
			"DATABASE_PATH="+databasePath,
			"HTTP_ADDR="+addr,
		)
		require.NoError(t, cmd.Start())
		children = append(children, child{cmd: cmd, output: output, url: "http://" + addr})
	}
	for _, child := range children {
		child := child
		t.Cleanup(func() {
			_ = child.cmd.Process.Kill()
			_ = child.cmd.Wait()
		})
		waitForReady(t, child.url, child.output)
	}

	client := &http.Client{Timeout: 3 * time.Second}
	initial := createTodo(t, client, children[0].url, "shared item")

	const createCount = 30
	const updateCount = 20
	const readCount = 20
	errorsCh := make(chan error, createCount+updateCount+readCount)
	var wg sync.WaitGroup
	for i := range createCount {
		wg.Add(1)
		go func() {
			defer wg.Done()
			baseURL := children[i%len(children)].url
			_, err := createTodoE(client, baseURL, fmt.Sprintf("concurrent-%02d", i))
			errorsCh <- err
		}()
	}
	for i := range updateCount {
		wg.Add(1)
		go func() {
			defer wg.Done()
			baseURL := children[i%len(children)].url
			errorsCh <- updateTodoE(client, baseURL, initial.ID, i%2 == 0)
		}()
	}
	for i := range readCount {
		wg.Add(1)
		go func() {
			defer wg.Done()
			baseURL := children[i%len(children)].url
			_, err := listTodosE(client, baseURL)
			errorsCh <- err
		}()
	}
	wg.Wait()
	close(errorsCh)
	for err := range errorsCh {
		require.NoError(t, err)
	}

	firstList, err := listTodosE(client, children[0].url)
	require.NoError(t, err)
	secondList, err := listTodosE(client, children[1].url)
	require.NoError(t, err)
	require.Len(t, firstList, createCount+1)
	require.Len(t, secondList, createCount+1)
	assert.Equal(t, firstList, secondList)

	sqlDB, err := sql.Open("sqlite", databasePath)
	require.NoError(t, err)
	defer sqlDB.Close()
	var integrity string
	require.NoError(t, sqlDB.QueryRow("PRAGMA integrity_check").Scan(&integrity))
	assert.Equal(t, "ok", integrity)
	var journalMode string
	require.NoError(t, sqlDB.QueryRow("PRAGMA journal_mode").Scan(&journalMode))
	assert.Equal(t, "wal", journalMode)
}

func reserveAddress(t *testing.T) string {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	addr := listener.Addr().String()
	require.NoError(t, listener.Close())
	return addr
}

func waitForReady(t *testing.T, baseURL string, output *bytes.Buffer) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		resp, err := http.Get(baseURL + "/health/ready")
		if err == nil {
			resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("application did not become ready: %s", output.String())
}

func createTodo(t *testing.T, client *http.Client, baseURL, title string) todoResponse {
	t.Helper()
	todo, err := createTodoE(client, baseURL, title)
	require.NoError(t, err)
	return todo
}

func createTodoE(client *http.Client, baseURL, title string) (todoResponse, error) {
	var todo todoResponse
	body, err := json.Marshal(map[string]any{"title": title, "completed": false})
	if err != nil {
		return todo, err
	}
	resp, err := client.Post(baseURL+"/todos", "application/json", bytes.NewReader(body))
	if err != nil {
		return todo, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		responseBody, _ := io.ReadAll(resp.Body)
		return todo, fmt.Errorf("create status %d: %s", resp.StatusCode, responseBody)
	}
	if err := json.NewDecoder(resp.Body).Decode(&todo); err != nil {
		return todo, err
	}
	return todo, nil
}

func updateTodoE(client *http.Client, baseURL, id string, completed bool) error {
	body, err := json.Marshal(map[string]bool{"completed": completed})
	if err != nil {
		return err
	}
	req, err := http.NewRequest(http.MethodPut, baseURL+"/todos/"+id, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		responseBody, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("update status %d: %s", resp.StatusCode, responseBody)
	}
	return nil
}

func listTodosE(client *http.Client, baseURL string) ([]todoResponse, error) {
	resp, err := client.Get(baseURL + "/todos")
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		responseBody, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("list status %d: %s", resp.StatusCode, responseBody)
	}
	var todos []todoResponse
	if err := json.NewDecoder(resp.Body).Decode(&todos); err != nil {
		return nil, err
	}
	return todos, nil
}
