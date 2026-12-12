// Package mcp lets AI assistants such as Claude work in the service, through
// a Model Context Protocol server at /mcp (ADR-0028). The service's parts
// add tools; an assistant calls them with a key somebody made for it, and
// may do what that person may.
package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"reflect"
	"regexp"
	"runtime/debug"
	"slices"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/jsonschema-go/jsonschema"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/iszla/tegel/core"
	"github.com/iszla/tegel/core/problem"
	"github.com/iszla/tegel/modules/auth"
)

// Path is where assistants connect, after the tenant's prefix if there is
// one.
const Path = "/mcp"

// Server is the MCP server.
type Server struct {
	tokens  *auth.Tokens
	log     *slog.Logger
	now     func() time.Time
	fail    func(error)
	tools   map[string]Tool
	explain []string
	allow   func(ctx context.Context, perm string) (bool, error)
	errors  []func(context.Context, error) (string, bool)
}

// Option changes how New sets up the server.
type Option func(*Server)

// WithClock replaces time.Now, for tests.
func WithClock(now func() time.Time) Option { return func(s *Server) { s.now = now } }

// New serves the tools that are added before the app starts. Construct it
// after auth.New, which has to have tokens among its authenticators.
func New(app *core.App, tokens *auth.Tokens, opts ...Option) *Server {
	s := &Server{tokens: tokens, log: app.Logger("mcp"), now: time.Now, fail: app.AddError, tools: map[string]Tool{}}
	for _, o := range opts {
		o(s)
	}
	if tokens == nil {
		app.AddError(errors.New("mcp: tokens are required"))
		return s
	}
	app.Use(s.guard)
	app.Routes(func(r chi.Router) {
		// Built here, when every part of the service has added its tools.
		r.Handle(Path, s.handler(app))
	})
	return s
}

func (s *Server) handler(app *core.App) http.Handler {
	version := "devel"
	if b, ok := debug.ReadBuildInfo(); ok && b.Main.Version != "" {
		version = b.Main.Version
	}
	srv := sdk.NewServer(&sdk.Implementation{Name: app.Name(), Version: version}, &sdk.ServerOptions{
		Instructions: strings.Join(s.explain, "\n\n"),
		Capabilities: &sdk.ServerCapabilities{Tools: &sdk.ToolCapabilities{}},
	})
	for _, t := range s.tools {
		t.add(srv)
	}
	srv.AddReceivingMiddleware(s.listAllowed)
	return sdk.NewStreamableHTTPHandler(func(*http.Request) *sdk.Server { return srv }, &sdk.StreamableHTTPOptions{
		Stateless: true, JSONResponse: true,
		// A proxy on the same machine sends the service's public host. A web
		// page that tries the same has no key.
		DisableLocalhostProtection: true,
	})
}

// guard lets keys open the MCP server only, and the server only be opened
// by keys.
func (s *Server) guard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		here := routePath(r) == Path
		p, ok := auth.From(r.Context())
		key := ok && p.Attrs[attr] != ""
		switch {
		case here && !key:
			w.Header().Set("WWW-Authenticate", "Bearer")
			problem.Write(w, r, problem.New(http.StatusUnauthorized, "connect with a key made for an assistant"))
		case key && !here:
			problem.Write(w, r, problem.New(http.StatusForbidden, "an assistant's key only opens "+Path))
		default:
			if here {
				r = r.WithContext(context.WithValue(r.Context(), originKey{}, origin(r)))
			}
			next.ServeHTTP(w, r)
		}
	})
}

type originKey struct{}

func origin(r *http.Request) string {
	if r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https" {
		return "https://" + r.Host
	}
	return "http://" + r.Host
}

// Origin is the address the assistant connected to, "https://app.example",
// for links in a tool's answer. It comes from the assistant's own request:
// don't use it for anybody else.
func Origin(ctx context.Context) string {
	o, _ := ctx.Value(originKey{}).(string)
	return o
}

// routePath is the path after the tenant's prefix.
func routePath(r *http.Request) string {
	if c := chi.RouteContext(r.Context()); c != nil && c.RoutePath != "" {
		return c.RoutePath
	}
	return r.URL.Path
}

// Explain tells assistants what the service is about, before they see its
// tools: what the words mean and how the parts belong together. Each part
// of the service adds its own.
func (s *Server) Explain(text string) { s.explain = append(s.explain, text) }

// Allow decides who may use a tool, by its Perm: with modules/authz,
// func(ctx, perm) { return az.Can(ctx, perm, authz.All) }. Tools somebody
// may not use aren't shown to their assistant. Without it every tool is
// allowed.
func (s *Server) Allow(fn func(ctx context.Context, perm string) (bool, error)) { s.allow = fn }

// Errors says what an assistant may read of an error, so that it can do
// better: fn returns false for errors it doesn't know. An error nobody knows
// is logged and shown as "internal error".
func (s *Server) Errors(fn func(ctx context.Context, err error) (string, bool)) {
	s.errors = append(s.errors, fn)
}

// Tool is something an assistant can do.
type Tool struct {
	// Name is the tool's id: letters, digits and _. Start it with the part of
	// the service it belongs to, "tracker_create_task".
	Name string
	// Title is for people, Description for the assistant: what it does, when
	// to use it and what it returns.
	Title, Description string
	// Perm is checked by the function given to Allow. Finer checks, such as
	// for one project, belong in the tool.
	Perm string
	// Writes marks a tool that changes something, Destroys one that deletes
	// or that can't be undone. A key that only reads has neither.
	Writes, Destroys bool

	add func(*sdk.Server)
}

var toolName = regexp.MustCompile(`^[A-Za-z0-9_]{1,64}$`)

// Add adds a tool. In is a struct: its fields are the tool's arguments,
// named by their json tags and optional with omitempty. Describe them with a
// jsonschema tag, and list allowed values with an enum tag ("low,high").
// What fn returns is sent as JSON, or as it is when it is a string.
//
// fn's ctx has the tenant and the principal, as in a request of that person.
func Add[In, Out any](s *Server, t Tool, fn func(ctx context.Context, in In) (Out, error)) {
	schema, err := schemaOf[In]()
	_, twice := s.tools[t.Name]
	switch {
	case !toolName.MatchString(t.Name):
		err = errors.New("a name is 1 to 64 letters, digits and _")
	case twice:
		err = errors.New("there are two")
	case t.Description == "":
		err = errors.New("it needs a description")
	}
	if err != nil {
		s.fail(fmt.Errorf("mcp: tool %q: %w", t.Name, err))
		return
	}
	no, destroys := false, t.Destroys
	t.Writes = t.Writes || t.Destroys
	tool := &sdk.Tool{Name: t.Name, Title: t.Title, Description: t.Description, InputSchema: schema, Annotations: &sdk.ToolAnnotations{
		Title: t.Title, ReadOnlyHint: !t.Writes, DestructiveHint: &destroys, OpenWorldHint: &no,
	}}
	t.add = func(srv *sdk.Server) {
		sdk.AddTool(srv, tool, func(ctx context.Context, _ *sdk.CallToolRequest, in In) (*sdk.CallToolResult, any, error) {
			text, err := run(ctx, s, t, in, fn)
			if err != nil {
				return nil, nil, err // shown to the assistant as it is
			}
			return &sdk.CallToolResult{Content: []sdk.Content{&sdk.TextContent{Text: text}}}, nil, nil
		})
	}
	s.tools[t.Name] = t
}

var errInternal = errors.New("internal error")

// run calls a tool and returns an error an assistant may read.
func run[In, Out any](ctx context.Context, s *Server, t Tool, in In, fn func(context.Context, In) (Out, error)) (text string, err error) {
	begun := s.now()
	log := s.log.With("tool", t.Name)
	if p, ok := auth.From(ctx); ok {
		log = log.With("subject", p.Subject)
	}
	defer func() {
		if p := recover(); p != nil {
			log.ErrorContext(ctx, "a tool panicked", "panic", p, "stack", string(debug.Stack()))
			text, err = "", errInternal
		}
	}()
	if ok, err := s.may(ctx, t); err != nil {
		log.ErrorContext(ctx, "checking a tool's permission", "err", err)
		return "", errInternal
	} else if !ok {
		return "", errors.New("you may not use this tool")
	}
	out, err := fn(ctx, in)
	if err != nil {
		for _, known := range s.errors {
			if text, ok := known(ctx, err); ok {
				log.InfoContext(ctx, "tool refused", "reason", text)
				return "", errors.New(text)
			}
		}
		log.ErrorContext(ctx, "a tool failed", "err", err)
		return "", errInternal
	}
	log.InfoContext(ctx, "tool used", "duration", s.now().Sub(begun))
	if text, ok := any(out).(string); ok {
		return text, nil
	}
	b, err := json.Marshal(out)
	if err != nil {
		log.ErrorContext(ctx, "a tool's answer can't be written", "err", err)
		return "", errInternal
	}
	return string(b), nil
}

// may reports whether the caller's key and permissions allow t.
func (s *Server) may(ctx context.Context, t Tool) (bool, error) {
	p, ok := auth.From(ctx)
	if !ok || t.Writes && p.Attrs[attr] != attrWrites {
		return false, nil
	}
	if s.allow == nil || t.Perm == "" {
		return true, nil
	}
	return s.allow(ctx, t.Perm)
}

// listAllowed leaves out the tools the caller may not use.
func (s *Server) listAllowed(next sdk.MethodHandler) sdk.MethodHandler {
	return func(ctx context.Context, method string, req sdk.Request) (sdk.Result, error) {
		res, err := next(ctx, method, req)
		list, ok := res.(*sdk.ListToolsResult)
		if err != nil || !ok {
			return res, err
		}
		shown := *list
		shown.Tools = []*sdk.Tool{}
		for _, t := range list.Tools {
			if ok, err := s.may(ctx, s.tools[t.Name]); err != nil {
				s.log.ErrorContext(ctx, "checking a tool's permission", "tool", t.Name, "err", err)
				return nil, errInternal
			} else if ok {
				shown.Tools = append(shown.Tools, t)
			}
		}
		return &shown, nil
	}
}

// schemaOf describes In, with the values in enum tags.
func schemaOf[In any]() (*jsonschema.Schema, error) {
	t := reflect.TypeFor[In]()
	if t.Kind() != reflect.Struct {
		return nil, errors.New("its arguments must be a struct")
	}
	schema, err := jsonschema.For[In](nil)
	if err != nil {
		return nil, err
	}
	enums(t, schema)
	return schema, nil
}

func enums(t reflect.Type, schema *jsonschema.Schema) {
	for t.Kind() == reflect.Pointer || t.Kind() == reflect.Slice {
		if t.Kind() == reflect.Slice {
			if schema = schema.Items; schema == nil {
				return
			}
		}
		t = t.Elem()
	}
	if t.Kind() != reflect.Struct {
		return
	}
	for f := range t.Fields() {
		name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
		at := schema.Properties[name]
		if at == nil {
			continue
		}
		if list := f.Tag.Get("enum"); list != "" {
			to := at
			if at.Items != nil {
				to = at.Items
			}
			for v := range strings.SplitSeq(list, ",") {
				to.Enum = append(to.Enum, v)
			}
		}
		enums(f.Type, at)
	}
}

// Tools are the names of the tools that were added, sorted.
func (s *Server) Tools() []string {
	out := make([]string, 0, len(s.tools))
	for name := range s.tools {
		out = append(out, name)
	}
	slices.Sort(out)
	return out
}
