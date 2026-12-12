// Package mcptest calls a service's MCP tools in tests, as an assistant
// does.
package mcptest

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/iszla/tegel/modules/mcp"
	"github.com/iszla/tegel/tegeltest"
)

// Assistant is connected to a service.
type Assistant struct {
	tb      testing.TB
	session *sdk.ClientSession
}

type withKey string

func (k withKey) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer "+string(k))
	return http.DefaultTransport.RoundTrip(r)
}

// Connect connects with a key from mcp.Server.Issue. base is the tenant's
// prefix, "/acme", or "". It returns an error when the key is refused.
func Connect(tb testing.TB, srv *tegeltest.Server, base, key string) (*Assistant, error) {
	tb.Helper()
	c := sdk.NewClient(&sdk.Implementation{Name: "mcptest", Version: "1"}, nil)
	url := srv.NewRequest(http.MethodGet, base+mcp.Path, nil).URL.String()
	s, err := c.Connect(tb.Context(), &sdk.StreamableClientTransport{Endpoint: url, HTTPClient: &http.Client{Transport: withKey(key)}}, nil)
	if err != nil {
		return nil, err
	}
	tb.Cleanup(func() { _ = s.Close() })
	return &Assistant{tb: tb, session: s}, nil
}

// Instructions are what the service tells assistants first.
func (a *Assistant) Instructions() string { return a.session.InitializeResult().Instructions }

// List returns the tools the key may use.
func (a *Assistant) List() []*sdk.Tool {
	a.tb.Helper()
	res, err := a.session.ListTools(a.tb.Context(), nil)
	if err != nil {
		a.tb.Fatal(err)
	}
	return res.Tools
}

// Tools returns their names, sorted.
func (a *Assistant) Tools() []string {
	a.tb.Helper()
	names := []string{}
	for _, t := range a.List() {
		names = append(names, t.Name)
	}
	return names
}

// Try calls a tool with args, a struct or a map, and returns its answer, or
// the error the assistant sees.
func (a *Assistant) Try(tool string, args any) (string, error) {
	a.tb.Helper()
	res, err := a.session.CallTool(a.tb.Context(), &sdk.CallToolParams{Name: tool, Arguments: args})
	if err != nil {
		return "", err
	}
	text := ""
	var textSb77 strings.Builder
	for _, c := range res.Content {
		if t, ok := c.(*sdk.TextContent); ok {
			textSb77.WriteString(t.Text)
		}
	}
	text += textSb77.String()
	if res.IsError {
		return "", errors.New(text)
	}
	return text, nil
}

// Call is Try for a tool that has to work. out gets the answer's JSON,
// unless it is nil.
func (a *Assistant) Call(tool string, args, out any) string {
	a.tb.Helper()
	text, err := a.Try(tool, args)
	if err != nil {
		a.tb.Fatalf("%s: %v", tool, err)
	}
	if out != nil {
		if err := json.Unmarshal([]byte(text), out); err != nil {
			a.tb.Fatalf("%s: %v in %s", tool, err, text)
		}
	}
	return text
}
