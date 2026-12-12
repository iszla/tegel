package workspace

import (
	"context"
	"net/http"
	"slices"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/iszla/tegel/modules/automations"
	"github.com/iszla/tegel/modules/i18n"
	"github.com/iszla/tegel/modules/openapi"
)

type (
	// workspaceOptionDTO is something to choose.
	workspaceOptionDTO struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}
	// workspaceFieldDTO is a field of a record, or a parameter of an action.
	workspaceFieldDTO struct {
		ID       string               `json:"id"`
		Label    string               `json:"label"`
		Ref      string               `json:"ref" doc:"what the record's value is called as a parameter"`
		Kind     string               `json:"kind" enum:"text,number,money,choice,person,date"`
		Ops      []string             `json:"ops" nullable:"false" doc:"how a condition can compare it"`
		Options  []workspaceOptionDTO `json:"options" nullable:"false"`
		Required bool                 `json:"required"`
		Long     bool                 `json:"long"`
	}
	// workspaceSubjectDTO is a sort of record.
	workspaceSubjectDTO struct {
		ID     string              `json:"id"`
		Label  string              `json:"label"`
		About  []string            `json:"about" nullable:"false" doc:"other subjects it belongs to, whose actions work too"`
		Fields []workspaceFieldDTO `json:"fields" nullable:"false"`
	}
	// workspaceEventDTO is something that can happen.
	workspaceEventDTO struct {
		ID      string `json:"id"`
		Label   string `json:"label"`
		Subject string `json:"subject"`
	}
	// workspaceActionDTO is something an automation can do.
	workspaceActionDTO struct {
		ID       string              `json:"id"`
		Label    string              `json:"label"`
		Subjects []string            `json:"subjects" nullable:"false" doc:"what it works on; empty: anything"`
		Params   []workspaceFieldDTO `json:"params" nullable:"false"`
	}
	// workspaceIdeaDTO is an automation to start from.
	workspaceIdeaDTO struct {
		Name  string           `json:"name"`
		About string           `json:"about"`
		Rule  WorkspaceRuleDTO `json:"rule"`
	}
	// workspaceAutomationFormDTO is what the form needs, in the caller's language.
	workspaceAutomationFormDTO struct {
		Subjects []workspaceSubjectDTO `json:"subjects" nullable:"false"`
		Events   []workspaceEventDTO   `json:"events" nullable:"false"`
		Actions  []workspaceActionDTO  `json:"actions" nullable:"false"`
		Ideas    []workspaceIdeaDTO    `json:"ideas" nullable:"false"`
	}
	// workspaceConditionDTO compares a field.
	workspaceConditionDTO struct {
		Field string `json:"field"`
		Op    string `json:"op" enum:"is,is_not,over,under,contains,empty,not_empty"`
		Value string `json:"value" maxLength:"1000"`
	}
	// workspaceRuleActionDTO is one thing an automation does.
	workspaceRuleActionDTO struct {
		Type   string            `json:"type"`
		Params map[string]string `json:"params"`
	}
	// WorkspaceRuleDTO is an automation. Exported, as Huma leaves out the
	// fields of embedded types that aren't.
	WorkspaceRuleDTO struct { //nolint:revive // names the schema, which all kits share
		Name       string                   `json:"name" maxLength:"200"`
		Event      string                   `json:"event"`
		Conditions []workspaceConditionDTO  `json:"conditions" nullable:"false"`
		WaitMS     int64                    `json:"waitMs" minimum:"0"`
		Actions    []workspaceRuleActionDTO `json:"actions" nullable:"false"`
		Enabled    bool                     `json:"enabled"`
		Version    int64                    `json:"version" doc:"as it was read; 0 for a new one"`
	}
	// workspaceSavedRuleDTO is an automation that has been saved.
	workspaceSavedRuleDTO struct {
		WorkspaceRuleDTO
		ID     string           `json:"id"`
		Owner  string           `json:"owner" doc:"name of the member whose rights it has"`
		Paused string           `json:"paused" enum:",manual,limit" doc:"why it is off"`
		Latest *workspaceRunDTO `json:"latest,omitempty" doc:"its latest run"`
	}
	// workspaceRunDTO is one run of an automation.
	workspaceRunDTO struct {
		ID       string     `json:"id"`
		Rule     string     `json:"rule"`
		RuleName string     `json:"ruleName" doc:"as it was then"`
		Record   string     `json:"record" doc:"title of what it was about; empty when that is gone"`
		Path     string     `json:"path" doc:"the record's page inside the workspace"`
		Status   string     `json:"status" enum:"waiting,done,skipped,failed,stopped"`
		Reason   string     `json:"reason" enum:",gone,conditions,again,refused,error,unknown,paused,deleted,changed,access,loop,limit"`
		Message  string     `json:"message" doc:"why an action was refused"`
		Did      []string   `json:"did" nullable:"false" doc:"names of the actions it has done"`
		Action   string     `json:"action" doc:"name of the action that failed"`
		Created  time.Time  `json:"created"`
		At       time.Time  `json:"at" doc:"when it does its work"`
		Finished *time.Time `json:"finished,omitempty"`
	}
	// workspaceSwitchDTO turns an automation on or off.
	workspaceSwitchDTO struct {
		Enabled bool `json:"enabled"`
	}
)

type (
	ruleIn struct {
		ID   string `path:"id"`
		Body WorkspaceRuleDTO
	}
	switchIn struct {
		ID   string `path:"id"`
		Body workspaceSwitchDTO
	}
	runsIn struct {
		Rule   string `query:"rule"`
		Status string `query:"status" enum:",waiting,done,skipped,failed,stopped"`
		Before string `query:"before" doc:"id of the last run of the page before"`
	}
)

func (w *Workspace) registerAutomations(api *openapi.API) {
	if w.Rules == nil {
		return
	}
	huma.Register(api, op("AutomationForm", http.MethodGet, "/automation-form", "What automations can be made of (admins)"), admins(w, func(ctx context.Context, _ *struct{}) (*body[workspaceAutomationFormDTO], error) {
		f, err := w.automationForm(ctx)
		return &body[workspaceAutomationFormDTO]{f}, err
	}))
	huma.Register(api, op("Automations", http.MethodGet, "/automations", "The company's automations (admins)"), admins(w, func(ctx context.Context, _ *struct{}) (*body[[]workspaceSavedRuleDTO], error) {
		rules, err := w.Rules.Rules(ctx)
		if err != nil {
			return nil, err
		}
		out, err := w.savedRules(ctx, rules)
		return &body[[]workspaceSavedRuleDTO]{out}, err
	}))
	huma.Register(api, op("Automation", http.MethodGet, "/automations/{id}", "One automation (admins)"), admins(w, func(ctx context.Context, in *userIn) (*body[workspaceSavedRuleDTO], error) {
		r, err := w.Rules.Rule(ctx, in.ID)
		if err != nil {
			return nil, w.ruleError(ctx, r, err)
		}
		return w.savedRule(ctx, r)
	}))
	huma.Register(api, op("AddAutomation", http.MethodPost, "/automations", "Add an automation (admins)"), admins(w, func(ctx context.Context, in *body[WorkspaceRuleDTO]) (*body[workspaceSavedRuleDTO], error) {
		r, err := w.SaveRule(ctx, in.Body.rule(""))
		if err != nil {
			return nil, err
		}
		return w.savedRule(ctx, r)
	}))
	huma.Register(api, op("SetAutomation", http.MethodPut, "/automations/{id}", "Change an automation (admins)"), admins(w, func(ctx context.Context, in *ruleIn) (*body[workspaceSavedRuleDTO], error) {
		r, err := w.SaveRule(ctx, in.Body.rule(in.ID))
		if err != nil {
			return nil, err
		}
		return w.savedRule(ctx, r)
	}))
	huma.Register(api, noContent(op("SwitchAutomation", http.MethodPut, "/automations/{id}/enabled", "Turn an automation on or off (admins)")), admins(w, func(ctx context.Context, in *switchIn) (*struct{}, error) {
		return nil, w.SwitchRule(ctx, in.ID, in.Body.Enabled)
	}))
	huma.Register(api, noContent(op("DeleteAutomation", http.MethodDelete, "/automations/{id}", "Remove an automation (admins)")), admins(w, func(ctx context.Context, in *userIn) (*struct{}, error) {
		return nil, w.DeleteRule(ctx, in.ID)
	}))
	huma.Register(api, op("AutomationRuns", http.MethodGet, "/automation-runs", "What the automations have done, newest first, 50 at a time (admins)"), admins(w, func(ctx context.Context, in *runsIn) (*body[[]workspaceRunDTO], error) {
		runs, err := w.Rules.Runs(ctx, automations.RunFilter{Rule: in.Rule, Status: automations.Status(in.Status), Before: in.Before, Limit: 50})
		if err != nil {
			return nil, w.ruleError(ctx, automations.Rule{}, err)
		}
		out, err := w.runDTOs(ctx, runs)
		return &body[[]workspaceRunDTO]{out}, err
	}))
}

// admins is Handle for people who have PermAdmin.
func admins[I, O any](w *Workspace, fn func(ctx context.Context, in *I) (*O, error)) func(context.Context, *I) (*O, error) {
	return Handle(w, func(ctx context.Context, in *I) (*O, error) {
		if err := w.Can(ctx, PermAdmin); err != nil {
			return nil, err
		}
		return fn(ctx, in)
	})
}

func (d WorkspaceRuleDTO) rule(id string) automations.Rule {
	r := automations.Rule{ID: id, Name: d.Name, Event: d.Event, Wait: time.Duration(min(d.WaitMS, int64(1e12))) * time.Millisecond, Enabled: d.Enabled, Version: d.Version}
	for _, c := range d.Conditions {
		r.Conditions = append(r.Conditions, automations.Condition{Field: c.Field, Op: automations.Op(c.Op), Value: c.Value})
	}
	for _, a := range d.Actions {
		r.Actions = append(r.Actions, automations.Action(a))
	}
	return r
}

func ruleDTO(r automations.Rule) WorkspaceRuleDTO {
	d := WorkspaceRuleDTO{Name: r.Name, Event: r.Event, Conditions: []workspaceConditionDTO{}, WaitMS: r.Wait.Milliseconds(), Actions: []workspaceRuleActionDTO{}, Enabled: r.Enabled, Version: r.Version}
	for _, c := range r.Conditions {
		d.Conditions = append(d.Conditions, workspaceConditionDTO{Field: c.Field, Op: string(c.Op), Value: c.Value})
	}
	for _, a := range r.Actions {
		if a.Params == nil {
			a.Params = map[string]string{}
		}
		d.Actions = append(d.Actions, workspaceRuleActionDTO(a))
	}
	return d
}

func (w *Workspace) savedRule(ctx context.Context, r automations.Rule) (*body[workspaceSavedRuleDTO], error) {
	out, err := w.savedRules(ctx, []automations.Rule{r})
	if err != nil {
		return nil, err
	}
	return &body[workspaceSavedRuleDTO]{out[0]}, nil
}

func (w *Workspace) savedRules(ctx context.Context, rules []automations.Rule) ([]workspaceSavedRuleDTO, error) {
	owners := []string{}
	for _, r := range rules {
		owners = append(owners, r.Owner)
	}
	people, err := w.People.People(ctx, owners)
	if err != nil {
		return nil, err
	}
	latest, err := w.Rules.Latest(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]workspaceSavedRuleDTO, len(rules))
	for i, r := range rules {
		out[i] = workspaceSavedRuleDTO{WorkspaceRuleDTO: ruleDTO(r), ID: r.ID, Owner: people[r.Owner].Name, Paused: r.Paused}
		if run, ok := latest[r.ID]; ok {
			d := w.runDTO(w.Texts.For(ctx), run)
			out[i].Latest = &d
		}
	}
	return out, nil
}

func (w *Workspace) runDTO(t *i18n.Printer, r automations.Run) workspaceRunDTO {
	label := func(id string) string {
		for _, a := range w.Rules.Catalog().Actions {
			if a.ID == id {
				return t.T(a.Label)
			}
		}
		return id
	}
	d := workspaceRunDTO{ID: r.ID, Rule: r.Rule, RuleName: r.RuleName, Status: string(r.Status), Reason: r.Reason, Message: r.Message, Did: []string{}, Created: r.Created, At: r.At}
	for _, a := range r.Did {
		d.Did = append(d.Did, label(a))
	}
	if r.Action != "" {
		d.Action = label(r.Action)
	}
	if !r.Finished.IsZero() {
		d.Finished = &r.Finished
	}
	return d
}

// runDTOs also finds what the runs were about, each kind of record at once.
func (w *Workspace) runDTOs(ctx context.Context, runs []automations.Run) ([]workspaceRunDTO, error) {
	subjects := map[string]string{} // event → subject
	for _, e := range w.Rules.Catalog().Events {
		subjects[e.ID] = e.Subject
	}
	ids := map[string][]string{}
	for _, r := range runs {
		if s := subjects[r.Event]; !slices.Contains(ids[s], r.Record) {
			ids[s] = append(ids[s], r.Record)
		}
	}
	found := map[string]map[string]Hit{}
	for s, list := range ids {
		hits, err := w.recordsOf(ctx, s, list)
		if err != nil {
			return nil, err
		}
		found[s] = hits
	}
	t := w.Texts.For(ctx)
	out := make([]workspaceRunDTO, len(runs))
	for i, r := range runs {
		out[i] = w.runDTO(t, r)
		hit := found[subjects[r.Event]][r.Record]
		out[i].Record, out[i].Path = hit.Title, hit.Path
	}
	return out, nil
}

func (w *Workspace) automationForm(ctx context.Context) (workspaceAutomationFormDTO, error) {
	t, cat := w.Texts.For(ctx), w.Rules.Catalog()
	out := workspaceAutomationFormDTO{Subjects: []workspaceSubjectDTO{}, Events: []workspaceEventDTO{}, Actions: []workspaceActionDTO{}, Ideas: []workspaceIdeaDTO{}}
	for _, s := range cat.Subjects {
		fields, err := w.fieldDTOs(ctx, t, s.Fields)
		if err != nil {
			return out, err
		}
		out.Subjects = append(out.Subjects, workspaceSubjectDTO{ID: s.ID, Label: t.T(s.Label), About: append([]string{}, s.About...), Fields: fields})
	}
	for _, e := range cat.Events {
		out.Events = append(out.Events, workspaceEventDTO{ID: e.ID, Label: t.T(e.Label), Subject: e.Subject})
	}
	for _, a := range cat.Actions {
		params, err := w.fieldDTOs(ctx, t, a.Params)
		if err != nil {
			return out, err
		}
		out.Actions = append(out.Actions, workspaceActionDTO{ID: a.ID, Label: t.T(a.Label), Subjects: append([]string{}, a.Subjects...), Params: params})
	}
	for _, i := range w.ideas {
		r, err := i.Rule(ctx, t)
		if err != nil {
			return out, err
		}
		r.Name, r.Enabled = t.T(i.Name), true
		out.Ideas = append(out.Ideas, workspaceIdeaDTO{Name: r.Name, About: t.T(i.About), Rule: ruleDTO(r)})
	}
	return out, nil
}

func (w *Workspace) fieldDTOs(ctx context.Context, t *i18n.Printer, fields []automations.Field) ([]workspaceFieldDTO, error) {
	out := make([]workspaceFieldDTO, len(fields))
	for i, f := range fields {
		out[i] = workspaceFieldDTO{ID: f.ID, Label: t.T(f.Label), Kind: string(f.Kind), Ops: []string{}, Options: []workspaceOptionDTO{}, Required: f.Required, Long: f.Long}
		out[i].Ref = out[i].Label
		if f.Ref != "" {
			out[i].Ref = t.T(f.Ref)
		}
		for _, o := range f.Kind.Ops() {
			out[i].Ops = append(out[i].Ops, string(o))
		}
		if f.Options == nil {
			continue
		}
		options, err := f.Options(ctx)
		if err != nil {
			return nil, err
		}
		for _, o := range options {
			out[i].Options = append(out[i].Options, workspaceOptionDTO(o))
		}
	}
	return out, nil
}
