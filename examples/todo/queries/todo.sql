-- name: ListTodos :many
SELECT * FROM todo
WHERE (CAST(sqlc.narg('q') AS TEXT) IS NULL OR title LIKE '%' || CAST(sqlc.narg('q') AS TEXT) || '%')
  AND (CAST(sqlc.narg('done') AS BOOLEAN) IS NULL OR done = CAST(sqlc.narg('done') AS BOOLEAN))
ORDER BY id;

-- name: GetTodo :one
SELECT * FROM todo WHERE id = ?;

-- name: CreateTodo :one
INSERT INTO todo (title) VALUES (?) RETURNING *;

-- name: UpdateTodo :one
UPDATE todo
SET title = coalesce(CAST(sqlc.narg('title') AS TEXT), title),
    done  = coalesce(CAST(sqlc.narg('done') AS BOOLEAN), done)
WHERE id = sqlc.arg('id')
RETURNING *;

-- name: DeleteTodo :execrows
DELETE FROM todo WHERE id = ?;
