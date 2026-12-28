-- name: ListTodos :many
SELECT id, title, completed FROM todos
ORDER BY rowid;

-- name: CreateTodo :one
INSERT INTO todos (id, title, completed)
SELECT ?, ?, ?
WHERE (SELECT COUNT(*) FROM todos) < CAST(sqlc.arg(max_todos) AS INTEGER)
RETURNING id, title, completed;

-- name: GetTodo :one
SELECT id, title, completed FROM todos
WHERE id = ? LIMIT 1;

-- name: UpdateTodo :one
UPDATE todos
SET title = COALESCE(sqlc.narg(title), title),
    completed = COALESCE(sqlc.narg(completed), completed)
WHERE id = sqlc.arg(id)
RETURNING id, title, completed;

-- name: DeleteTodo :one
DELETE FROM todos
WHERE id = ?
RETURNING id, title, completed;
