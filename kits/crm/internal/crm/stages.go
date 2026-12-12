package crm

import (
	"context"
	"database/sql"
	"encoding/json"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/iszla/tegel/kits/crm/internal/workspace"
)

const (
	maxStages    = 12
	maxTemplates = 50
)

// Stage is a step on the way to a deal.
type Stage struct {
	ID, Name string
	// Probability is how many of a hundred deals here are won, for
	// forecasts.
	Probability int
}

// ensure gives a tenant its first stages and email templates, once, in the
// company's language.
func (c *CRM) ensure(ctx context.Context) error {
	if _, ok := c.ready.Load(tenantOf(ctx)); ok {
		return nil
	}
	p, err := c.companyTexts(ctx)
	if err != nil {
		return err
	}
	err = c.db.Tx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, c.q(`INSERT INTO crm_tenants (tenant_id, created_ms) VALUES ($1, $2) ON CONFLICT (tenant_id) DO NOTHING`), tenantOf(ctx), c.now().UnixMilli())
		if err != nil {
			return err
		}
		if n, err := res.RowsAffected(); err != nil || n == 0 {
			return err
		}
		for i, s := range []Stage{{Name: p.T("crm.stage_enquiry"), Probability: 10}, {Name: p.T("crm.stage_meeting"), Probability: 30}, {Name: p.T("crm.stage_quote"), Probability: 50}, {Name: p.T("crm.stage_negotiation"), Probability: 80}} {
			if err := c.putStage(ctx, tx, newID("stg_"), s, i); err != nil {
				return err
			}
		}
		for i, name := range []string{"thanks", "reminder"} {
			t := Template{ID: newID("tpl_"), Name: p.T("crm.template_" + name), Texts: map[string]TemplateText{}}
			for _, lang := range c.ws.Texts.Languages() {
				in := c.ws.Texts.In(lang)
				t.Texts[lang] = TemplateText{Subject: in.T("crm.template_" + name + "_subject"), Text: in.T("crm.template_" + name + "_text")}
			}
			if err := c.putTemplate(ctx, tx, t, i); err != nil {
				return err
			}
		}
		return nil
	})
	if err == nil {
		c.ready.Store(tenantOf(ctx), true)
	}
	return err
}

func (c *CRM) putStage(ctx context.Context, tx *sql.Tx, id string, s Stage, position int) error {
	return c.exec(ctx, tx, `INSERT INTO crm_stages (tenant_id, id, name, probability, position) VALUES ($1, $2, $3, $4, $5)
ON CONFLICT (tenant_id, id) DO UPDATE SET name = excluded.name, probability = excluded.probability, position = excluded.position`, tenantOf(ctx), id, s.Name, s.Probability, position)
}

// Stages lists the stages in their order.
func (c *CRM) Stages(ctx context.Context) ([]Stage, error) {
	if err := c.may(ctx, PermView); err != nil {
		return nil, err
	}
	return c.stages(ctx, c.db)
}

func (c *CRM) stages(ctx context.Context, q querier) ([]Stage, error) {
	var out []Stage
	err := c.scan(ctx, q, `SELECT id, name, probability FROM crm_stages WHERE tenant_id = $1 ORDER BY position, id`, []any{tenantOf(ctx)}, func(rows *sql.Rows) error {
		var s Stage
		err := rows.Scan(&s.ID, &s.Name, &s.Probability)
		out = append(out, s)
		return err
	})
	return out, err
}

// SetStages replaces the list of stages. One without an id is new. A stage
// with open deals in it can't be left out. Needs workspace.PermAdmin.
func (c *CRM) SetStages(ctx context.Context, stages []Stage) error {
	if err := c.may(ctx, workspace.PermAdmin); err != nil {
		return err
	}
	if len(stages) == 0 || len(stages) > maxStages {
		return refuse("crm.stages", "Max", maxStages)
	}
	stages = slices.Clone(stages)
	names := map[string]bool{}
	for i := range stages {
		s := &stages[i]
		s.Name = strings.Join(strings.Fields(s.Name), " ")
		if key := strings.ToLower(s.Name); s.Name == "" || utf8.RuneCountInString(s.Name) > 40 || names[key] {
			return refuse("crm.stage_name", "Max", 40)
		}
		names[strings.ToLower(s.Name)] = true
		if s.Probability < 0 || s.Probability > 100 {
			return refuse("crm.probability")
		}
	}
	return c.db.Tx(ctx, func(tx *sql.Tx) error {
		old, err := c.stages(ctx, tx)
		if err != nil {
			return err
		}
		known := map[string]bool{}
		for _, o := range old {
			known[o.ID] = true
			if slices.ContainsFunc(stages, func(s Stage) bool { return s.ID == o.ID }) {
				continue
			}
			var n int
			if err := tx.QueryRowContext(ctx, c.q(`SELECT COUNT(*) FROM crm_deals WHERE tenant_id = $1 AND stage_id = $2 AND status = 'open'`), tenantOf(ctx), o.ID).Scan(&n); err != nil {
				return err
			}
			if n > 0 {
				return workspace.Refuse(workspace.ErrConflict, "crm.stage_in_use", "Stage", o.Name)
			}
			if err := c.exec(ctx, tx, `DELETE FROM crm_stages WHERE tenant_id = $1 AND id = $2`, tenantOf(ctx), o.ID); err != nil {
				return err
			}
		}
		for i, s := range stages {
			id := s.ID
			if id == "" {
				id = newID("stg_")
			} else if !known[id] {
				return refuse("crm.no_such_stage")
			}
			delete(known, id) // each once
			if err := c.putStage(ctx, tx, id, s, i); err != nil {
				return err
			}
		}
		return c.tell(ctx, tx, "stages.changed", "", "", nil)
	})
}

// Template is a text for email, in one or more languages. {contact},
// {customer} and {me} are replaced when it is chosen.
type Template struct {
	ID, Name string
	Texts    map[string]TemplateText
}

// TemplateText is a template in one language.
type TemplateText struct {
	Subject string `json:"subject"`
	Text    string `json:"text"`
}

func (c *CRM) putTemplate(ctx context.Context, tx *sql.Tx, t Template, position int) error {
	return c.exec(ctx, tx, `INSERT INTO crm_templates (tenant_id, id, name, texts, position) VALUES ($1, $2, $3, $4, $5)`, tenantOf(ctx), t.ID, t.Name, jsonText(t.Texts), position)
}

// Templates lists the email templates.
func (c *CRM) Templates(ctx context.Context) ([]Template, error) {
	if err := c.may(ctx, PermView); err != nil {
		return nil, err
	}
	var out []Template
	err := c.scan(ctx, c.db, `SELECT id, name, texts FROM crm_templates WHERE tenant_id = $1 ORDER BY position, id`, []any{tenantOf(ctx)}, func(rows *sql.Rows) error {
		var t Template
		var texts string
		if err := rows.Scan(&t.ID, &t.Name, &texts); err != nil {
			return err
		}
		out = append(out, t)
		return json.Unmarshal([]byte(texts), &out[len(out)-1].Texts)
	})
	return out, err
}

// SetTemplates replaces the email templates. Needs workspace.PermAdmin.
func (c *CRM) SetTemplates(ctx context.Context, templates []Template) error {
	if err := c.may(ctx, workspace.PermAdmin); err != nil {
		return err
	}
	if len(templates) > maxTemplates {
		return refuse("crm.templates", "Max", maxTemplates)
	}
	out := make([]Template, len(templates))
	for i, t := range templates {
		t.Name = strings.Join(strings.Fields(t.Name), " ")
		if t.Name == "" || utf8.RuneCountInString(t.Name) > 80 {
			return refuse("crm.template_name", "Max", 80)
		}
		t.ID = newID("tpl_")
		texts := map[string]TemplateText{}
		for lang, x := range t.Texts {
			if !slices.Contains(c.ws.Texts.Languages(), lang) {
				return refuse("crm.template_language")
			}
			if utf8.RuneCountInString(x.Subject) > 200 || utf8.RuneCountInString(x.Text) > maxText {
				return refuse("crm.too_long", "Max", maxText)
			}
			if x.Subject != "" || x.Text != "" {
				texts[lang] = x
			}
		}
		t.Texts = texts
		out[i] = t
	}
	return c.db.Tx(ctx, func(tx *sql.Tx) error {
		if err := c.exec(ctx, tx, `DELETE FROM crm_templates WHERE tenant_id = $1`, tenantOf(ctx)); err != nil {
			return err
		}
		for i, t := range out {
			if err := c.putTemplate(ctx, tx, t, i); err != nil {
				return err
			}
		}
		return nil
	})
}
