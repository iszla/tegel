package server_test

import (
	"bytes"
	"context"
	"os"
	"testing"

	"github.com/iszla/tegel/core"
	"github.com/iszla/tegel/examples/todo/internal/server"
	"github.com/iszla/tegel/tegeltest"
)

// The frontend's API types are generated from web/openapi.json; this keeps
// that file in step with the Go handlers. Fix with: cd web && npm run api
func TestCommittedSpecIsUpToDate(t *testing.T) {
	var out bytes.Buffer
	app := tegeltest.New(t, tegeltest.WithCoreOptions(core.WithArgs([]string{"openapi"}), core.WithStdout(&out)))
	server.Wire(app, web())
	if err := app.RunContext(context.Background()); err != nil {
		t.Fatal(err)
	}
	committed, err := os.ReadFile("../../web/openapi.json")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(committed, out.Bytes()) {
		t.Fatal("web/openapi.json is stale: run `npm run api` in web/")
	}
}
