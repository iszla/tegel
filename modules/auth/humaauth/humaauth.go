// Package humaauth connects auth to Huma: security schemes in the OpenAPI
// spec and per-operation guards.
package humaauth

import (
	"slices"
	"strings"

	"github.com/danielgtaylor/huma/v2"

	"github.com/iszla/tegel/modules/auth"
)

const metadataKey = "tegel.auth.policy"

// Security protects Huma operations.
type Security struct {
	auth    *auth.Auth
	schemes []auth.Scheme
}

// Install documents a's schemes in api's spec and adds the middleware that
// enforces Protect. Call it before registering operations.
func Install(api huma.API, a *auth.Auth) *Security {
	s := &Security{auth: a, schemes: a.Schemes()}
	oa := api.OpenAPI()
	if oa.Components.SecuritySchemes == nil {
		oa.Components.SecuritySchemes = map[string]*huma.SecurityScheme{}
	}
	for _, sc := range s.schemes {
		oa.Components.SecuritySchemes[sc.Name] = &huma.SecurityScheme{
			Type: sc.Type, Scheme: sc.HTTPScheme, In: sc.In, Name: sc.ParamName,
			BearerFormat: sc.BearerFormat, Description: sc.Description,
		}
	}
	api.UseMiddleware(func(ctx huma.Context, next func(huma.Context)) {
		pol, ok := ctx.Operation().Metadata[metadataKey].(auth.Policy)
		if !ok {
			next(ctx)
			return
		}
		status, challenges := a.Check(ctx.Context(), pol)
		if status == 0 {
			next(ctx)
			return
		}
		for _, c := range challenges {
			ctx.AppendHeader("WWW-Authenticate", c)
		}
		_ = huma.WriteErr(api, ctx, status, "")
	})
	return s
}

// Protect marks op as requiring an authenticated principal that passes
// rules, and documents that in the spec.
func (s *Security) Protect(op huma.Operation, rules ...auth.Rule) huma.Operation {
	pol := auth.NewPolicy(rules...)
	if op.Metadata == nil {
		op.Metadata = map[string]any{}
	}
	op.Metadata[metadataKey] = pol
	for _, sc := range s.schemes {
		if len(pol.Schemes) == 0 || slices.Contains(pol.Schemes, sc.Name) {
			op.Security = append(op.Security, map[string][]string{sc.Name: {}})
		}
	}
	op.Errors = append(op.Errors, 401)
	if len(pol.Roles) > 0 || len(pol.Schemes) > 0 {
		op.Errors = append(op.Errors, 403)
	}
	if len(pol.Roles) > 0 {
		note := "Requires role: " + strings.Join(pol.Roles, " or ") + "."
		if op.Description != "" {
			note = op.Description + "\n\n" + note
		}
		op.Description = note
	}
	return op
}
