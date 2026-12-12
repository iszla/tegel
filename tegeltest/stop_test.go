package tegeltest_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/iszla/tegel/core"
	"github.com/iszla/tegel/tegeltest"
)

// idleTransport records when the client lets go of its idle connections.
type idleTransport struct {
	http.RoundTripper
	closed func()
}

func (t idleTransport) CloseIdleConnections() { t.closed() }

// An idle connection the server has never seen a request on counts as busy,
// and holds up Stop until its timeout.
func TestIdleConnectionsCloseBeforeTheAppStops(t *testing.T) {
	var order []string
	t.Run("inner", func(t *testing.T) {
		app := tegeltest.New(t)
		app.Hook(core.Hook{Name: "probe", Stop: func(context.Context) error {
			order = append(order, "stop")
			return nil
		}})
		srv := tegeltest.Start(t, app)
		srv.Client.Transport = idleTransport{http.DefaultTransport, func() { order = append(order, "idle") }}
	})
	if len(order) != 2 || order[0] != "idle" {
		t.Fatalf("got %v, want the idle connections closed first", order)
	}
}
