package workspace

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/danielgtaylor/huma/v2"

	"github.com/iszla/tegel/modules/auth"
	"github.com/iszla/tegel/modules/authz"
	"github.com/iszla/tegel/modules/inbox"
	"github.com/iszla/tegel/modules/openapi"
	"github.com/iszla/tegel/modules/tenant"
)

// The API's types. Every kit in a service shares one set of schema names,
// so these start with Workspace.
type (
	// workspaceSignInDTO is how to sign in.
	workspaceSignInDTO struct {
		URL string `json:"url" doc:"where to go to sign in, with return_to; empty: post username and password to /auth/login"`
	}
	// workspaceCompanyDTO is a company.
	workspaceCompanyDTO struct {
		ID   string `json:"id"`
		Name string `json:"name" doc:"empty until an owner has written one"`
		Base string `json:"base" doc:"where its pages start: empty, /acme or //acme.example"`
	}
	// workspaceMeDTO is the signed-in person and what the screens need.
	workspaceMeDTO struct {
		ID              string                `json:"id"`
		Name            string                `json:"name"`
		Language        string                `json:"language" doc:"what to show: their choice, the company's, or the browser's"`
		Languages       []string              `json:"languages" nullable:"false" doc:"languages to choose from"`
		ChosenLanguage  string                `json:"chosenLanguage" doc:"empty: the company's"`
		Theme           string                `json:"theme" enum:",light,dark" doc:"empty: the system's"`
		Email           string                `json:"email" doc:"where they get reminders"`
		Permissions     []string              `json:"permissions" nullable:"false"`
		Company         workspaceCompanyDTO   `json:"company"`
		CompanyLanguage string                `json:"companyLanguage" doc:"empty: the service's default"`
		Companies       []workspaceCompanyDTO `json:"companies" nullable:"false" doc:"the companies they are a member of"`
		Automates       bool                  `json:"automates" doc:"whether they can make automations"`
		Assists         bool                  `json:"assists" doc:"AI assistants can be connected"`
	}
	// workspaceChoicesDTO is what a person chooses for themselves.
	workspaceChoicesDTO struct {
		Language string `json:"language" doc:"empty: the company's"`
		Theme    string `json:"theme" enum:",light,dark" doc:"empty: the system's"`
		Email    string `json:"email" maxLength:"200" doc:"where they get reminders, and answers to what they send"`
	}
	// workspaceSettingsDTO is the company's settings.
	workspaceSettingsDTO struct {
		Name     string `json:"name" maxLength:"100"`
		Language string `json:"language" doc:"empty: the service's default"`
	}
	// workspaceMemberDTO is a member of the company.
	workspaceMemberDTO struct {
		ID   string `json:"id"`
		Name string `json:"name" doc:"empty when they are no longer a user"`
		Role string `json:"role" doc:"owner, staff, accountant, or empty"`
	}
	// workspaceRoleDTO is a member's role.
	workspaceRoleDTO struct {
		Role string `json:"role" enum:"owner,staff,accountant"`
	}
	// workspacePersonDTO is a user who can be made a member.
	workspacePersonDTO struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}
	// workspaceHitDTO is something a search found.
	workspaceHitDTO struct {
		Title  string `json:"title"`
		Detail string `json:"detail"`
		Path   string `json:"path" doc:"its page inside the workspace"`
	}
	// workspaceGroupDTO is what a search found of one kind.
	workspaceGroupDTO struct {
		Kind string            `json:"kind"`
		Hits []workspaceHitDTO `json:"hits" nullable:"false"`
	}
)

type (
	body[T any] struct{ Body T }
	userIn      struct {
		ID string `path:"id"`
	}
	memberIn struct {
		ID   string `path:"id"`
		Body workspaceRoleDTO
	}
	queryIn struct {
		Q string `query:"q" maxLength:"200"`
	}
)

// APIError turns the kits' errors into HTTP answers, with a RefusalError in the
// caller's language.
func (w *Workspace) APIError(ctx context.Context, err error) error {
	text := ""
	if refusal, ok := errors.AsType[*RefusalError](err); ok {
		text = w.Texts.For(ctx).T(refusal.Text, refusal.Pairs...)
	} else if err != nil {
		text = err.Error()
	}
	switch {
	case err == nil:
		return nil
	case errors.Is(err, ErrNotFound), errors.Is(err, inbox.ErrNotFound):
		return huma.Error404NotFound("not found")
	case errors.Is(err, ErrForbidden):
		return huma.Error403Forbidden("not allowed")
	case errors.Is(err, ErrInvalid), errors.Is(err, inbox.ErrInvalid):
		return huma.Error422UnprocessableEntity(text)
	case errors.Is(err, ErrConflict):
		return huma.Error409Conflict(text)
	}
	return err
}

// Handle wraps an API handler of any kit: 404 without a company, 401
// without a user, 403 for somebody who isn't a member of the company, and
// the kits' errors as answers. What a member may do, fn checks itself.
func Handle[I, O any](w *Workspace, fn func(ctx context.Context, in *I) (*O, error)) func(context.Context, *I) (*O, error) {
	return func(ctx context.Context, in *I) (*O, error) {
		if err := w.Enter(ctx); err != nil {
			return nil, err
		}
		out, err := fn(ctx, in)
		return out, w.APIError(ctx, err)
	}
}

// Enter makes the checks of Handle for a plain route, as an HTTP error.
func (w *Workspace) Enter(ctx context.Context) error {
	if _, ok := tenant.Lookup(ctx); !ok {
		return huma.Error404NotFound("")
	}
	p, ok := auth.From(ctx)
	if !ok {
		return huma.Error401Unauthorized("sign in")
	}
	if err := w.ensure(ctx); err != nil {
		return err
	}
	member, err := w.member(ctx, p)
	if err != nil {
		return err
	}
	if !member {
		return huma.Error403Forbidden("not a member of this company")
	}
	return nil
}

// member reports whether p belongs to the company: a user who is one of its
// members, or an app that has any of the kits' permissions in it.
func (w *Workspace) member(ctx context.Context, p *auth.Principal) (bool, error) {
	if kind, id, _ := strings.Cut(authz.SubjectOf(p), ":"); kind == "user" {
		return w.Authz.IsMember(ctx, id)
	}
	perms, err := w.Permissions(ctx)
	return len(perms) > 0, err
}

func op(id, method, path, summary string) huma.Operation {
	return huma.Operation{OperationID: "workspace" + id, Method: method, Path: "/api/workspace" + path, Summary: summary, Tags: []string{"workspace"}}
}

func noContent(o huma.Operation) huma.Operation {
	o.DefaultStatus = http.StatusNoContent
	return o
}

func (w *Workspace) companyDTO(c Company) workspaceCompanyDTO {
	return workspaceCompanyDTO{ID: c.ID, Name: c.Name, Base: w.Tenants.Base(c.ID)}
}

func (w *Workspace) me(ctx context.Context) (*body[workspaceMeDTO], error) {
	id := UserID(ctx)
	people, err := w.People.People(ctx, []string{id})
	if err != nil {
		return nil, err
	}
	choices, err := w.Choices(ctx)
	if err != nil {
		return nil, err
	}
	perms, err := w.Permissions(ctx)
	if err != nil {
		return nil, err
	}
	company, err := w.Company(ctx)
	if err != nil {
		return nil, err
	}
	companies, err := w.Companies(ctx)
	if err != nil {
		return nil, err
	}
	automates, err := w.automates(ctx)
	if err != nil {
		return nil, err
	}
	me := workspaceMeDTO{
		Automates: automates, Assists: w.MCP != nil,
		ID: id, Name: people[id].Name, Language: w.Texts.For(ctx).Lang(), Languages: w.Texts.Languages(), ChosenLanguage: choices.Language, Theme: choices.Theme, Email: choices.Email,
		Permissions: perms, Company: w.companyDTO(company), CompanyLanguage: company.Language, Companies: []workspaceCompanyDTO{},
	}
	for _, c := range companies {
		me.Companies = append(me.Companies, w.companyDTO(c))
	}
	return &body[workspaceMeDTO]{me}, nil
}

func (w *Workspace) registerAPI(api *openapi.API) {
	huma.Register(api, op("SignIn", http.MethodGet, "/signin", "How to sign in (public)"), func(context.Context, *struct{}) (*body[workspaceSignInDTO], error) {
		return &body[workspaceSignInDTO]{workspaceSignInDTO{URL: w.People.SignInURL()}}, nil
	})
	huma.Register(api, op("Me", http.MethodGet, "/me", "The signed-in person"), Handle(w, func(ctx context.Context, _ *struct{}) (*body[workspaceMeDTO], error) {
		return w.me(ctx)
	}))
	huma.Register(api, noContent(op("SetChoices", http.MethodPut, "/me", "Choose language and theme")), Handle(w, func(ctx context.Context, in *body[workspaceChoicesDTO]) (*struct{}, error) {
		return nil, w.SetChoices(ctx, Choices(in.Body))
	}))
	huma.Register(api, noContent(op("SetCompany", http.MethodPut, "/company", "Change the company's settings (admins)")), Handle(w, func(ctx context.Context, in *body[workspaceSettingsDTO]) (*struct{}, error) {
		return nil, w.SetCompany(ctx, in.Body.Name, in.Body.Language)
	}))
	huma.Register(api, op("Members", http.MethodGet, "/members", "The company's members"), Handle(w, func(ctx context.Context, _ *struct{}) (*body[[]workspaceMemberDTO], error) {
		members, err := w.Members(ctx)
		out := make([]workspaceMemberDTO, len(members))
		for i, m := range members {
			out[i] = workspaceMemberDTO(m)
		}
		return &body[[]workspaceMemberDTO]{out}, err
	}))
	huma.Register(api, noContent(op("SetMember", http.MethodPut, "/members/{id}", "Add a member or change their role (admins)")), Handle(w, func(ctx context.Context, in *memberIn) (*struct{}, error) {
		return nil, w.SetMember(ctx, in.ID, in.Body.Role)
	}))
	huma.Register(api, noContent(op("RemoveMember", http.MethodDelete, "/members/{id}", "Remove a member (admins)")), Handle(w, func(ctx context.Context, in *userIn) (*struct{}, error) {
		return nil, w.RemoveMember(ctx, in.ID)
	}))
	huma.Register(api, op("FindUsers", http.MethodGet, "/users", "Find users to add as members (admins)"), Handle(w, func(ctx context.Context, in *queryIn) (*body[[]workspacePersonDTO], error) {
		people, err := w.FindUsers(ctx, in.Q)
		out := make([]workspacePersonDTO, len(people))
		for i, p := range people {
			out[i] = workspacePersonDTO(p)
		}
		return &body[[]workspacePersonDTO]{out}, err
	}))
	w.registerInbox(api)
	w.registerAutomations(api)
	w.registerAssistants(api)
	huma.Register(api, op("Search", http.MethodGet, "/search", "Search everything the caller may see"), Handle(w, func(ctx context.Context, in *queryIn) (*body[[]workspaceGroupDTO], error) {
		groups, err := w.Find(ctx, in.Q)
		out := make([]workspaceGroupDTO, len(groups))
		for i, g := range groups {
			out[i] = workspaceGroupDTO{Kind: g.Kind, Hits: make([]workspaceHitDTO, len(g.Hits))}
			for j, h := range g.Hits {
				out[i].Hits[j] = workspaceHitDTO(h)
			}
		}
		return &body[[]workspaceGroupDTO]{out}, err
	}))
}
