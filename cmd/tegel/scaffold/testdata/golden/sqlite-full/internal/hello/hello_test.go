package hello

import (
	"net/http"
	"strings"
	"testing"

	"github.com/danielgtaylor/huma/v2/humatest"
)

func TestGreet(t *testing.T) {
	_, api := humatest.New(t)
	Register(api)

	res := api.Get("/api/hello/tegel")
	if res.Code != http.StatusOK || !strings.Contains(res.Body.String(), `"message":"Hello, tegel!"`) {
		t.Fatalf("%d %s", res.Code, res.Body)
	}
}

func TestGreetRejectsLongNames(t *testing.T) {
	_, api := humatest.New(t)
	Register(api)

	if res := api.Get("/api/hello/" + strings.Repeat("x", 51)); res.Code != http.StatusUnprocessableEntity {
		t.Fatalf("%d %s", res.Code, res.Body)
	}
}
