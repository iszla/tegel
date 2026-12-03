// Package hello is an example Huma operation. Replace it with your API.
package hello

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
)

// GreetingDTO is the response body. Handlers only return DTOs, never
// database rows.
type GreetingDTO struct {
	Message string `json:"message" example:"Hello, world!"`
}

type greetInput struct {
	Name string `path:"name" maxLength:"50" example:"world"`
}

type greetOutput struct {
	Body GreetingDTO
}

// Register adds the operations to api.
func Register(api huma.API) {
	huma.Register(api, huma.Operation{
		OperationID: "greet",
		Method:      http.MethodGet,
		Path:        "/api/hello/{name}",
		Summary:     "Say hello",
		Tags:        []string{"Hello"},
	}, greet)
}

func greet(_ context.Context, in *greetInput) (*greetOutput, error) {
	return &greetOutput{Body: GreetingDTO{Message: "Hello, " + in.Name + "!"}}, nil
}
