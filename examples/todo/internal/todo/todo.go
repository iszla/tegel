// Package todo is the todo HTTP API: Huma operations with DTOs, backed by
// the sqlc store. Store rows never leave this package; responses are DTOs.
package todo

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/iszla/tegel/examples/todo/internal/store"
)

// TodoDTO is the API representation of a todo.
type TodoDTO struct {
	ID        int64     `json:"id" example:"1"`
	Title     string    `json:"title" example:"Buy milk"`
	Done      bool      `json:"done"`
	CreatedAt time.Time `json:"created_at"`
}

func toDTO(t store.Todo) TodoDTO {
	return TodoDTO{ID: t.ID, Title: t.Title, Done: t.Done, CreatedAt: t.CreatedAt}
}

type listInput struct {
	Q    string `query:"q" maxLength:"100" doc:"Search in titles; case-insensitive for ASCII letters"`
	Done string `query:"done" enum:"true,false" doc:"Only done or only open todos"`
}

type listOutput struct {
	Body []TodoDTO
}

type idInput struct {
	ID int64 `path:"id" minimum:"1"`
}

type todoOutput struct {
	Body TodoDTO
}

type createInput struct {
	Body struct {
		Title string `json:"title" minLength:"1" maxLength:"200"`
	}
}

type createOutput struct {
	Location string `header:"Location"`
	Body     TodoDTO
}

type updateInput struct {
	ID   int64 `path:"id" minimum:"1"`
	Body struct {
		Title *string `json:"title,omitempty" minLength:"1" maxLength:"200"`
		Done  *bool   `json:"done,omitempty"`
	}
}

type handlers struct {
	q store.Querier
}

// Register adds the todo operations to api.
func Register(api huma.API, q store.Querier) {
	h := handlers{q: q}
	huma.Register(api, huma.Operation{
		OperationID: "list-todos", Method: http.MethodGet, Path: "/api/todos",
		Summary: "List todos", Tags: []string{"Todos"},
	}, h.list)
	huma.Register(api, huma.Operation{
		OperationID: "create-todo", Method: http.MethodPost, Path: "/api/todos",
		Summary: "Create a todo", Tags: []string{"Todos"}, DefaultStatus: http.StatusCreated,
	}, h.create)
	huma.Register(api, huma.Operation{
		OperationID: "get-todo", Method: http.MethodGet, Path: "/api/todos/{id}",
		Summary: "Get a todo", Tags: []string{"Todos"},
	}, h.get)
	huma.Register(api, huma.Operation{
		OperationID: "update-todo", Method: http.MethodPatch, Path: "/api/todos/{id}",
		Summary: "Update a todo", Tags: []string{"Todos"},
	}, h.update)
	huma.Register(api, huma.Operation{
		OperationID: "delete-todo", Method: http.MethodDelete, Path: "/api/todos/{id}",
		Summary: "Delete a todo", Tags: []string{"Todos"}, DefaultStatus: http.StatusNoContent,
	}, h.delete)
}

// containing is a LIKE ... ESCAPE '\' pattern for text containing s
// literally: its \, % and _ are escaped, so they are not wildcards.
func containing(s string) string {
	return "%" + strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s) + "%"
}

var errNotFound = huma.Error404NotFound("todo not found")

func notFound(err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return errNotFound
	}
	return err
}

func (h handlers) list(ctx context.Context, in *listInput) (*listOutput, error) {
	params := store.ListTodosParams{}
	if in.Q != "" {
		params.Q = sql.NullString{String: containing(in.Q), Valid: true}
	}
	if in.Done != "" {
		params.Done = sql.NullBool{Bool: in.Done == "true", Valid: true}
	}
	rows, err := h.q.ListTodos(ctx, params)
	if err != nil {
		return nil, err
	}
	out := &listOutput{Body: make([]TodoDTO, 0, len(rows))}
	for _, r := range rows {
		out.Body = append(out.Body, toDTO(r))
	}
	return out, nil
}

func (h handlers) create(ctx context.Context, in *createInput) (*createOutput, error) {
	t, err := h.q.CreateTodo(ctx, in.Body.Title)
	if err != nil {
		return nil, err
	}
	return &createOutput{Location: "/api/todos/" + strconv.FormatInt(t.ID, 10), Body: toDTO(t)}, nil
}

func (h handlers) get(ctx context.Context, in *idInput) (*todoOutput, error) {
	t, err := h.q.GetTodo(ctx, in.ID)
	if err != nil {
		return nil, notFound(err)
	}
	return &todoOutput{Body: toDTO(t)}, nil
}

func (h handlers) update(ctx context.Context, in *updateInput) (*todoOutput, error) {
	params := store.UpdateTodoParams{ID: in.ID}
	if in.Body.Title != nil {
		params.Title = sql.NullString{String: *in.Body.Title, Valid: true}
	}
	if in.Body.Done != nil {
		params.Done = sql.NullBool{Bool: *in.Body.Done, Valid: true}
	}
	t, err := h.q.UpdateTodo(ctx, params)
	if err != nil {
		return nil, notFound(err)
	}
	return &todoOutput{Body: toDTO(t)}, nil
}

func (h handlers) delete(ctx context.Context, in *idInput) (*struct{}, error) {
	n, err := h.q.DeleteTodo(ctx, in.ID)
	if err != nil {
		return nil, err
	}
	if n == 0 {
		return nil, errNotFound
	}
	return nil, nil //nolint:nilnil // huma: no response body
}
