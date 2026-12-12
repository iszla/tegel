package workspace

import (
	"context"
	"database/sql"
	"fmt"
	"net/mail"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/iszla/tegel/modules/tenant"
)

// Company is a tenant as its people see it.
type Company struct {
	ID string
	// Name is empty until an owner has written one.
	Name string
	// Language is for people who haven't chosen one; "": the service's.
	Language string
}

// Choices are what a person has chosen for themselves in a company.
type Choices struct {
	Language string // "": the company's
	Theme    string // "": the system's, "light" or "dark"
	// Email is where they get reminders, and answers to email they send.
	// The directory of users doesn't know it.
	Email string
}

// Company returns the company of ctx.
func (w *Workspace) Company(ctx context.Context) (Company, error) { return w.CompanyIn(ctx, nil) }

// CompanyIn is Company inside a transaction. There, anything that asks the
// database by another way than tx can wait for itself.
func (w *Workspace) CompanyIn(ctx context.Context, tx *sql.Tx) (Company, error) {
	c := Company{ID: tenant.From(ctx)}
	row := w.DB.QueryRowContext
	if tx != nil {
		row = tx.QueryRowContext
	}
	err := row(ctx, w.q(`SELECT name, language FROM workspace_companies WHERE tenant_id = $1`), c.ID).Scan(&c.Name, &c.Language)
	return c, none(err)
}

// SetCompany changes the company's name and language. The caller needs
// PermAdmin.
func (w *Workspace) SetCompany(ctx context.Context, name, language string) error {
	if err := w.Can(ctx, PermAdmin); err != nil {
		return err
	}
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > 100 {
		return Refuse(ErrInvalid, "workspace.name_length", "Max", 100)
	}
	if err := w.checkLanguage(language); err != nil {
		return err
	}
	_, err := w.DB.ExecContext(ctx, w.q(`INSERT INTO workspace_companies (tenant_id, name, language, updated_ms) VALUES ($1, $2, $3, $4)
ON CONFLICT (tenant_id) DO UPDATE SET name = excluded.name, language = excluded.language, updated_ms = excluded.updated_ms`),
		tenant.From(ctx), name, language, w.now().UnixMilli())
	if err == nil {
		w.record(ctx, "workspace.company_changed", tenant.From(ctx), map[string]any{"name": name, "language": language})
	}
	return err
}

// Companies lists the companies the caller is a member of, in the order
// the service lists its tenants.
func (w *Workspace) Companies(ctx context.Context) ([]Company, error) {
	var out []Company
	for _, id := range w.Tenants.All() {
		ctx := tenant.With(ctx, id)
		member, err := w.Authz.IsMember(ctx, UserID(ctx))
		if err != nil {
			return nil, err
		}
		if !member {
			continue
		}
		c, err := w.Company(ctx)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, nil
}

// Choices returns what the caller has chosen.
func (w *Workspace) Choices(ctx context.Context) (Choices, error) {
	var c Choices
	err := w.DB.QueryRowContext(ctx, w.q(`SELECT language, theme, email FROM workspace_people WHERE tenant_id = $1 AND user_id = $2`),
		tenant.From(ctx), UserID(ctx)).Scan(&c.Language, &c.Theme, &c.Email)
	return c, none(err)
}

// SetChoices stores what the caller has chosen.
func (w *Workspace) SetChoices(ctx context.Context, c Choices) error {
	if err := w.checkLanguage(c.Language); err != nil {
		return err
	}
	if !slices.Contains([]string{"", "light", "dark"}, c.Theme) {
		return fmt.Errorf("%w: theme must be light, dark or empty", ErrInvalid)
	}
	if c.Email = strings.TrimSpace(c.Email); c.Email != "" {
		if a, err := mail.ParseAddress(c.Email); err != nil || a.Address != c.Email {
			return Refuse(ErrInvalid, "workspace.email")
		}
	}
	_, err := w.DB.ExecContext(ctx, w.q(`INSERT INTO workspace_people (tenant_id, user_id, language, theme, email, updated_ms) VALUES ($1, $2, $3, $4, $5, $6)
ON CONFLICT (tenant_id, user_id) DO UPDATE SET language = excluded.language, theme = excluded.theme, email = excluded.email, updated_ms = excluded.updated_ms`),
		tenant.From(ctx), UserID(ctx), c.Language, c.Theme, c.Email, w.now().UnixMilli())
	return err
}

func (w *Workspace) checkLanguage(lang string) error {
	if lang != "" && !slices.Contains(w.Texts.Languages(), lang) {
		return fmt.Errorf("%w: no texts in language %q", ErrInvalid, lang)
	}
	return nil
}

// userLanguage and companyLanguage answer i18n. They run for every text
// made outside a known language, and a failing database must not stop the
// text: it comes in the next language in line.
func (w *Workspace) userLanguage(ctx context.Context) string {
	if _, ok := tenant.Lookup(ctx); !ok || UserID(ctx) == "" {
		return ""
	}
	c, err := w.Choices(ctx)
	if err != nil {
		w.log.WarnContext(ctx, "reading the user's language failed", "err", err)
	}
	return c.Language
}

func (w *Workspace) companyLanguage(ctx context.Context) string {
	if _, ok := tenant.Lookup(ctx); !ok {
		return ""
	}
	c, err := w.Company(ctx)
	if err != nil {
		w.log.WarnContext(ctx, "reading the company's language failed", "err", err)
	}
	return c.Language
}

// Permissions lists which of the kits' permissions the caller has anywhere
// in the company, so the screens can leave out what would be refused.
func (w *Workspace) Permissions(ctx context.Context) ([]string, error) {
	known := map[string]bool{PermAdmin: true}
	for _, perms := range w.allowed {
		for _, p := range perms {
			known[p] = true
		}
	}
	for _, s := range w.sources {
		known[s.Perm] = true
	}
	out := []string{}
	for p := range known {
		scopes, all, err := w.Authz.Scopes(ctx, p)
		if err != nil {
			return nil, err
		}
		if all || len(scopes) > 0 {
			out = append(out, p)
		}
	}
	slices.Sort(out)
	return out, nil
}
