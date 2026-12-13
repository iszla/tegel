package crm

import (
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/go-chi/chi/v5"

	"github.com/iszla/tegel/core/problem"
	"github.com/iszla/tegel/kits/crm/internal/workspace"
	"github.com/iszla/tegel/modules/files"
	"github.com/iszla/tegel/modules/openapi"
)

// The API's types. Every kit in a service shares one set of schema names,
// so these start with Crm.
type (
	// crmStageDTO is a step on the way to a deal.
	crmStageDTO struct {
		ID          string `json:"id" doc:"empty for a new one"`
		Name        string `json:"name"`
		Probability int    `json:"probability" doc:"percent of deals here that are won"`
	}
	// crmSetupDTO is what screens need to know once.
	crmSetupDTO struct {
		Stages   []crmStageDTO `json:"stages" nullable:"false"`
		Currency string        `json:"currency" doc:"of new deals"`
		Mail     bool          `json:"mail" doc:"whether email can be sent"`
		Reasons  []string      `json:"reasons" nullable:"false" doc:"why a deal can be lost"`
	}
	// WriteDTO is what can be written about a deal. It is exported because
	// Huma leaves out embedded types that aren't; it is no schema of its own.
	WriteDTO struct {
		Name     string `json:"name"`
		Value    int64  `json:"value" doc:"in the currency's smallest unit (öre)"`
		Currency string `json:"currency" doc:"empty: the configured one"`
		Closes   string `json:"closes" doc:"expected date, 2026-12-31, or empty"`
		Owner    string `json:"owner" doc:"id of the member; empty: you, or as it was"`
	}
	// crmNewDealDTO is a deal to add.
	crmNewDealDTO struct {
		WriteDTO
		Customer string `json:"customer"`
		Stage    string `json:"stage,omitempty" doc:"empty: the first"`
	}
	// crmChangeDealDTO is a change to a deal.
	crmChangeDealDTO struct {
		WriteDTO
		Version int64 `json:"version" doc:"the version the change was made from"`
	}
	// crmMoveDTO moves a deal.
	crmMoveDTO struct {
		Status string `json:"status" enum:"open,won,lost"`
		Stage  string `json:"stage,omitempty" doc:"for open"`
		Reason string `json:"reason,omitempty" doc:"for lost"`
	}
	// crmDealDTO is a deal.
	crmDealDTO struct {
		WriteDTO
		ID           string          `json:"id"`
		Customer     string          `json:"customer"`
		CustomerName string          `json:"customerName"`
		Status       string          `json:"status" enum:"open,won,lost"`
		Stage        string          `json:"stage" doc:"the last one it was in while open"`
		Reason       string          `json:"reason"`
		Version      int64           `json:"version"`
		Created      time.Time       `json:"created"`
		Updated      time.Time       `json:"updated"`
		Closed       *time.Time      `json:"closed,omitempty" doc:"when it was won or lost"`
		Next         *crmFollowUpDTO `json:"next,omitempty" doc:"the follow-up due first"`
		More         int             `json:"more" doc:"how many other follow-ups there are"`
	}
	// crmDealsDTO is a page of deals.
	crmDealsDTO struct {
		Deals []crmDealDTO `json:"deals" nullable:"false"`
		Total int          `json:"total"`
	}
	// crmBoardDTO is the open deals.
	crmBoardDTO struct {
		Stages []crmStageDTO `json:"stages" nullable:"false"`
		Deals  []crmDealDTO  `json:"deals" nullable:"false"`
		Won    int           `json:"won" doc:"how many were won this month"`
		Lost   int           `json:"lost"`
	}
	// crmFollowUpWriteDTO is what can be written about a follow-up.
	crmFollowUpWriteDTO struct {
		Customer string `json:"customer,omitempty" doc:"for a new one without a deal"`
		Deal     string `json:"deal,omitempty" doc:"for a new one"`
		What     string `json:"what"`
		Due      string `json:"due" doc:"2026-12-31"`
		Person   string `json:"person,omitempty" doc:"who does it; empty: you"`
	}
	// crmFollowUpDTO is something a member will do.
	crmFollowUpDTO struct {
		ID           string     `json:"id"`
		Customer     string     `json:"customer"`
		CustomerName string     `json:"customerName"`
		Deal         string     `json:"deal"`
		DealName     string     `json:"dealName"`
		What         string     `json:"what"`
		Due          string     `json:"due"`
		Person       string     `json:"person"`
		Done         *time.Time `json:"done,omitempty"`
	}
	// crmDoneDTO marks a follow-up as done or not.
	crmDoneDTO struct {
		Done bool `json:"done"`
	}
	// crmCountDTO is a number of things.
	crmCountDTO struct {
		Count int `json:"count"`
	}
	// crmEntryWriteDTO is something to write in a timeline.
	crmEntryWriteDTO struct {
		Customer string    `json:"customer,omitempty" doc:"when there is no deal"`
		Deal     string    `json:"deal,omitempty"`
		Contact  string    `json:"contact,omitempty"`
		Kind     string    `json:"kind" enum:"note,call,meeting"`
		Text     string    `json:"text"`
		At       time.Time `json:"at,omitzero" doc:"when it happened; empty: now"`
	}
	// crmTextDTO is a new text for an entry.
	crmTextDTO struct {
		Text string `json:"text"`
	}
	// crmFileDTO is a file in a timeline.
	crmFileDTO struct {
		ID   string `json:"id"`
		Name string `json:"name"`
		Size int64  `json:"size"`
	}
	// crmEntryDTO is something in a timeline.
	crmEntryDTO struct {
		ID           string            `json:"id"`
		Customer     string            `json:"customer"`
		CustomerName string            `json:"customerName"`
		Deal         string            `json:"deal"`
		DealName     string            `json:"dealName"`
		Contact      string            `json:"contact"`
		Kind         string            `json:"kind" enum:"note,call,meeting,file,email,change"`
		Text         string            `json:"text"`
		Author       string            `json:"author"`
		Data         map[string]string `json:"data" doc:"an email's to and subject, or what a change was; automation is the one that did it, if one did"`
		At           time.Time         `json:"at"`
		Files        []crmFileDTO      `json:"files" nullable:"false"`
		Mail         string            `json:"mail" doc:"how far an email has come: queued, sent, failed or unknown (empty)"`
	}
	// crmEntriesDTO is a page of a timeline.
	crmEntriesDTO struct {
		Entries []crmEntryDTO `json:"entries" nullable:"false"`
		Next    string        `json:"next" doc:"empty on the last page"`
	}
	// crmEmailDTO is an email to a customer.
	crmEmailDTO struct {
		Customer string `json:"customer,omitempty"`
		Deal     string `json:"deal,omitempty"`
		Contact  string `json:"contact,omitempty" doc:"the contact person it is to"`
		To       string `json:"to"`
		Subject  string `json:"subject"`
		Text     string `json:"text"`
	}
	// crmTemplateDTO is a text for email.
	crmTemplateDTO struct {
		ID    string                        `json:"id,omitempty"`
		Name  string                        `json:"name"`
		Texts map[string]crmTemplateTextDTO `json:"texts" doc:"by language; {contact}, {customer} and {me} are replaced by the screen"`
	}
	// crmTemplateTextDTO is a template in one language.
	crmTemplateTextDTO struct {
		Subject string `json:"subject"`
		Text    string `json:"text"`
	}
	// crmAboutDTO is what a list of customers shows.
	crmAboutDTO struct {
		Customer    string           `json:"customer"`
		Open        map[string]int64 `json:"open" doc:"value of the open deals, by currency"`
		LastContact *time.Time       `json:"lastContact,omitempty"`
	}
	// crmReportDTO is about the deals in one currency.
	crmReportDTO struct {
		Currency   string           `json:"currency"`
		Currencies []string         `json:"currencies" nullable:"false"`
		Stages     []crmStageSumDTO `json:"stages" nullable:"false"`
		Months     []crmMonthDTO    `json:"months" nullable:"false" doc:"the last twelve, the latest last"`
		Reasons    []crmReasonDTO   `json:"reasons" nullable:"false"`
		Forecast   []crmForecastDTO `json:"forecast" nullable:"false"`
	}
	// crmSumDTO is an amount of some deals.
	crmSumDTO struct {
		Value int64 `json:"value"`
		Count int   `json:"count"`
	}
	// crmStageSumDTO is the open deals in a stage.
	crmStageSumDTO struct {
		ID          string    `json:"id"`
		Name        string    `json:"name"`
		Probability int       `json:"probability"`
		Sum         crmSumDTO `json:"sum"`
	}
	// crmMonthDTO is the deals decided in a month.
	crmMonthDTO struct {
		Month string    `json:"month"`
		Won   crmSumDTO `json:"won"`
		Lost  crmSumDTO `json:"lost"`
	}
	// crmReasonDTO is the deals lost for a reason.
	crmReasonDTO struct {
		Reason string    `json:"reason"`
		Sum    crmSumDTO `json:"sum"`
	}
	// crmForecastDTO is the open deals expected to be decided in a month.
	crmForecastDTO struct {
		Month    string    `json:"month" doc:"empty: no date"`
		Expected int64     `json:"expected" doc:"value times the stage's probability"`
		Sum      crmSumDTO `json:"sum"`
	}
	// crmHookDTO is an address that is told about events.
	crmHookDTO struct {
		ID      string   `json:"id"`
		URL     string   `json:"url"`
		Events  []string `json:"events" nullable:"false"`
		Enabled bool     `json:"enabled" doc:"false when it has failed for too long"`
		Failing bool     `json:"failing" doc:"the last message didn't arrive; it is tried again"`
	}
	// crmNewHookDTO is an address to tell.
	crmNewHookDTO struct {
		URL    string   `json:"url"`
		Events []string `json:"events" nullable:"false" doc:"deal.won, or deal.* for all about deals"`
	}
	// crmSecretDTO is what a webhook's receiver checks signatures with.
	crmSecretDTO struct {
		Secret string `json:"secret" doc:"shown only now"`
	}
	// crmIDDTO is the id of something new.
	crmIDDTO struct {
		ID string `json:"id"`
	}
)

type (
	body[T any] struct{ Body T }
	idIn        struct {
		ID string `path:"id"`
	}
	withID[T any] struct {
		ID   string `path:"id"`
		Body T
	}
	ownerIn struct {
		Owner string `query:"owner" doc:"empty: everybody"`
	}
	dealsIn struct {
		Q        string `query:"q" maxLength:"200"`
		Status   string `query:"status" enum:"open,won,lost"`
		Stage    string `query:"stage"`
		Owner    string `query:"owner"`
		Customer string `query:"customer"`
		ClosesBy string `query:"closesBy" doc:"expected by this date"`
		Offset   int    `query:"offset" minimum:"0"`
		Limit    int    `query:"limit" minimum:"1" maximum:"200" default:"50"`
	}
	followUpsIn struct {
		Person   string `query:"person"`
		Customer string `query:"customer"`
		Deal     string `query:"deal"`
		Done     bool   `query:"done" doc:"those that are done instead"`
	}
	entriesIn struct {
		Customer string `query:"customer"`
		Deal     string `query:"deal"`
		Written  bool   `query:"written" doc:"only what people wrote or sent"`
		After    string `query:"after"`
		Limit    int    `query:"limit" minimum:"1" maximum:"100" default:"30"`
	}
	reportIn struct {
		Owner    string `query:"owner" doc:"empty: everybody"`
		Currency string `query:"currency"`
	}
	customersIn struct {
		IDs []string `query:"ids,explode" maxItems:"200"`
	}
)

func (d WriteDTO) deal() Deal {
	return Deal{Name: d.Name, Value: d.Value, Currency: d.Currency, Closes: d.Closes, Owner: d.Owner}
}

func moment(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}

func each[A, B any](list []A, fn func(A) B) []B {
	out := make([]B, len(list))
	for i, x := range list {
		out[i] = fn(x)
	}
	return out
}

func stageDTO(s Stage) crmStageDTO { return crmStageDTO(s) }

func sumDTO(s Sum) crmSumDTO { return crmSumDTO(s) }

func dealDTO(d Deal) crmDealDTO {
	out := crmDealDTO{
		Name: d.Name, Value: d.Value, Currency: d.Currency, Closes: d.Closes, Owner: d.Owner,
		ID: d.ID, Customer: d.Customer, CustomerName: d.CustomerName, Status: d.Status, Stage: d.Stage, Reason: d.Reason, Version: d.Version,
		Created: d.Created, Updated: d.Updated, Closed: moment(d.Closed), More: d.More,
	}
	if d.Next != nil {
		f := followUpDTO(*d.Next)
		out.Next = &f
	}
	return out
}

func templateDTO(t Template) crmTemplateDTO {
	out := crmTemplateDTO{ID: t.ID, Name: t.Name, Texts: map[string]crmTemplateTextDTO{}}
	for lang, x := range t.Texts {
		out.Texts[lang] = crmTemplateTextDTO(x)
	}
	return out
}

func (t crmTemplateDTO) template() Template {
	out := Template{Name: t.Name, Texts: map[string]TemplateText{}}
	for lang, x := range t.Texts {
		out.Texts[lang] = TemplateText(x)
	}
	return out
}

func followUpDTO(f FollowUp) crmFollowUpDTO {
	return crmFollowUpDTO{ID: f.ID, Customer: f.Customer, CustomerName: f.CustomerName, Deal: f.Deal, DealName: f.DealName, What: f.What, Due: f.Due, Person: f.Person, Done: moment(f.Done)}
}

func entryDTO(e Entry) crmEntryDTO {
	return crmEntryDTO{
		ID: e.ID, Customer: e.Customer, CustomerName: e.CustomerName, Deal: e.Deal, DealName: e.DealName, Contact: e.Contact, Kind: e.Kind, Text: e.Text, Author: e.Author,
		Data: e.Data, At: e.At, Mail: e.Mail, Files: each(e.Files, func(f File) crmFileDTO { return crmFileDTO(f) }),
	}
}

func reportDTO(r Report) crmReportDTO {
	return crmReportDTO{
		Currency: r.Currency, Currencies: r.Currencies,
		Stages: each(r.Stages, func(s StageSum) crmStageSumDTO {
			return crmStageSumDTO{ID: s.ID, Name: s.Name, Probability: s.Probability, Sum: sumDTO(s.Sum)}
		}),
		Months:  each(r.Months, func(m MonthSum) crmMonthDTO { return crmMonthDTO{m.Month, sumDTO(m.Won), sumDTO(m.Lost)} }),
		Reasons: each(r.Reasons, func(s ReasonSum) crmReasonDTO { return crmReasonDTO{s.Reason, sumDTO(s.Sum)} }),
		Forecast: each(r.Forecast, func(f ForecastSum) crmForecastDTO {
			return crmForecastDTO{Month: f.Month, Expected: f.Expected, Sum: sumDTO(f.Sum)}
		}),
	}
}

func op(id, method, path, summary string) huma.Operation {
	o := huma.Operation{OperationID: "crm" + id, Method: method, Path: "/api/crm" + path, Summary: summary, Tags: []string{"crm"}}
	return o
}

// register adds an operation that answers with a T.
func register[I, T any](c *CRM, api *openapi.API, o huma.Operation, fn func(ctx context.Context, in *I) (T, error)) {
	huma.Register(api, o, workspace.Handle(c.ws, func(ctx context.Context, in *I) (*body[T], error) {
		v, err := fn(ctx, in)
		return &body[T]{v}, err
	}))
}

// registerDo adds an operation that answers with nothing.
func registerDo[I any](c *CRM, api *openapi.API, o huma.Operation, fn func(ctx context.Context, in *I) error) {
	o.DefaultStatus = http.StatusNoContent
	huma.Register(api, o, workspace.Handle(c.ws, func(ctx context.Context, in *I) (*struct{}, error) { return nil, fn(ctx, in) }))
}

func (c *CRM) registerAPI(api *openapi.API) {
	c.registerSettings(api)
	c.registerDeals(api)
	c.registerTimeline(api)
	c.registerFollowUps(api)
	register(c, api, op("Report", http.MethodGet, "/report", "Sums of the deals"), func(ctx context.Context, in *reportIn) (crmReportDTO, error) {
		r, err := c.Report(ctx, in.Owner, in.Currency)
		return reportDTO(r), err
	})
	register(c, api, op("Customers", http.MethodGet, "/customers", "Open deals and last contact of some customers"), func(ctx context.Context, in *customersIn) ([]crmAboutDTO, error) {
		list, err := c.Customers(ctx, in.IDs)
		return each(list, func(a About) crmAboutDTO {
			return crmAboutDTO{Customer: a.Customer, Open: a.Open, LastContact: moment(a.LastContact)}
		}), err
	})
}

func (c *CRM) registerSettings(api *openapi.API) {
	register(c, api, op("Setup", http.MethodGet, "/setup", "The stages and other settings"), func(ctx context.Context, _ *struct{}) (crmSetupDTO, error) {
		stages, err := c.Stages(ctx)
		return crmSetupDTO{Stages: each(stages, stageDTO), Currency: c.cfg.Currency, Mail: c.mail.Configured(), Reasons: reasons()}, err
	})
	registerDo(c, api, op("SetStages", http.MethodPut, "/stages", "Replace the stages"), func(ctx context.Context, in *body[[]crmStageDTO]) error {
		return c.SetStages(ctx, each(in.Body, func(s crmStageDTO) Stage { return Stage(s) }))
	})
	register(c, api, op("Templates", http.MethodGet, "/templates", "Texts for email"), func(ctx context.Context, _ *struct{}) ([]crmTemplateDTO, error) {
		list, err := c.Templates(ctx)
		return each(list, templateDTO), err
	})
	registerDo(c, api, op("SetTemplates", http.MethodPut, "/templates", "Replace the texts for email"), func(ctx context.Context, in *body[[]crmTemplateDTO]) error {
		return c.SetTemplates(ctx, each(in.Body, crmTemplateDTO.template))
	})
	register(c, api, op("Webhooks", http.MethodGet, "/webhooks", "Addresses that are told about events"), func(ctx context.Context, _ *struct{}) ([]crmHookDTO, error) {
		list, err := c.Hooks(ctx)
		out := make([]crmHookDTO, len(list))
		for i, s := range list {
			out[i] = crmHookDTO{ID: s.ID, URL: s.URL, Events: s.Events, Enabled: s.Enabled, Failing: !s.FailingSince.IsZero()}
		}
		return out, err
	})
	register(c, api, op("AddWebhook", http.MethodPost, "/webhooks", "Tell an address about events"), func(ctx context.Context, in *body[crmNewHookDTO]) (crmSecretDTO, error) {
		secret, err := c.AddHook(ctx, in.Body.URL, in.Body.Events)
		return crmSecretDTO{secret}, err
	})
	registerDo(c, api, op("DeleteWebhook", http.MethodDelete, "/webhooks/{id}", "Stop telling an address"), func(ctx context.Context, in *idIn) error {
		return c.DeleteHook(ctx, in.ID)
	})
}

func (c *CRM) registerDeals(api *openapi.API) {
	register(c, api, op("Board", http.MethodGet, "/board", "The open deals by stage"), func(ctx context.Context, in *ownerIn) (crmBoardDTO, error) {
		b, err := c.Board(ctx, in.Owner)
		return crmBoardDTO{Stages: each(b.Stages, stageDTO), Deals: each(b.Deals, dealDTO), Won: b.Won, Lost: b.Lost}, err
	})
	register(c, api, op("Deals", http.MethodGet, "/deals", "Find deals"), func(ctx context.Context, in *dealsIn) (crmDealsDTO, error) {
		list, total, err := c.Deals(ctx, DealFilter(*in))
		return crmDealsDTO{Deals: each(list, dealDTO), Total: total}, err
	})
	register(c, api, op("CreateDeal", http.MethodPost, "/deals", "Add a deal"), func(ctx context.Context, in *body[crmNewDealDTO]) (crmIDDTO, error) {
		d := in.Body.deal()
		d.Customer, d.Stage = in.Body.Customer, in.Body.Stage
		id, err := c.CreateDeal(ctx, d)
		return crmIDDTO{id}, err
	})
	register(c, api, op("Deal", http.MethodGet, "/deals/{id}", "A deal"), func(ctx context.Context, in *idIn) (crmDealDTO, error) {
		d, err := c.Deal(ctx, in.ID)
		return dealDTO(d), err
	})
	registerDo(c, api, op("UpdateDeal", http.MethodPut, "/deals/{id}", "Change a deal"), func(ctx context.Context, in *withID[crmChangeDealDTO]) error {
		d := in.Body.deal()
		d.ID, d.Version = in.ID, in.Body.Version
		return c.UpdateDeal(ctx, d)
	})
	registerDo(c, api, op("MoveDeal", http.MethodPost, "/deals/{id}/move", "Put a deal in a stage, or mark it as won or lost"), func(ctx context.Context, in *withID[crmMoveDTO]) error {
		return c.Move(ctx, in.ID, in.Body.Status, in.Body.Stage, in.Body.Reason)
	})
	registerDo(c, api, op("DeleteDeal", http.MethodDelete, "/deals/{id}", "Delete a deal; its timeline and follow-ups stay with the customer"), func(ctx context.Context, in *idIn) error {
		return c.DeleteDeal(ctx, in.ID)
	})
}

func (c *CRM) registerTimeline(api *openapi.API) {
	register(c, api, op("Entries", http.MethodGet, "/entries", "A timeline, the latest first (add files with a multipart POST to /api/crm/files)"), func(ctx context.Context, in *entriesIn) (crmEntriesDTO, error) {
		list, next, err := c.Entries(ctx, Timeline(*in))
		return crmEntriesDTO{Entries: each(list, entryDTO), Next: next}, err
	})
	register(c, api, op("Write", http.MethodPost, "/entries", "Write a note, call or meeting"), func(ctx context.Context, in *body[crmEntryWriteDTO]) (crmIDDTO, error) {
		b := in.Body
		id, err := c.Write(ctx, Entry{Customer: b.Customer, Deal: b.Deal, Contact: b.Contact, Kind: b.Kind, Text: b.Text, At: b.At})
		return crmIDDTO{id}, err
	})
	registerDo(c, api, op("Rewrite", http.MethodPut, "/entries/{id}", "Change a text you wrote"), func(ctx context.Context, in *withID[crmTextDTO]) error {
		return c.Rewrite(ctx, in.ID, in.Body.Text)
	})
	registerDo(c, api, op("DeleteEntry", http.MethodDelete, "/entries/{id}", "Delete something you wrote, and its files"), func(ctx context.Context, in *idIn) error {
		return c.DeleteEntry(ctx, in.ID)
	})
	register(c, api, op("SendEmail", http.MethodPost, "/email", "Send an email to a customer"), func(ctx context.Context, in *body[crmEmailDTO]) (crmIDDTO, error) {
		id, err := c.SendEmail(ctx, Letter(in.Body))
		return crmIDDTO{id}, err
	})
	registerDo(c, api, op("RetryEmail", http.MethodPost, "/entries/{id}/retry", "Send an email that failed again"), func(ctx context.Context, in *idIn) error {
		return c.RetryEmail(ctx, in.ID)
	})
}

func (c *CRM) registerFollowUps(api *openapi.API) {
	register(c, api, op("FollowUps", http.MethodGet, "/followups", "Follow-ups by when they are due"), func(ctx context.Context, in *followUpsIn) ([]crmFollowUpDTO, error) {
		list, err := c.FollowUps(ctx, FollowUpFilter{Person: in.Person, Customer: in.Customer, Deal: in.Deal, Done: in.Done})
		return each(list, followUpDTO), err
	})
	register(c, api, op("DueCount", http.MethodGet, "/followups/due", "How many of yours are due today or late"), func(ctx context.Context, _ *struct{}) (crmCountDTO, error) {
		n, err := c.DueCount(ctx)
		return crmCountDTO{n}, err
	})
	register(c, api, op("AddFollowUp", http.MethodPost, "/followups", "Add a follow-up to a deal or customer"), func(ctx context.Context, in *body[crmFollowUpWriteDTO]) (crmIDDTO, error) {
		b := in.Body
		id, err := c.PutFollowUp(ctx, FollowUp{Customer: b.Customer, Deal: b.Deal, What: b.What, Due: b.Due, Person: b.Person})
		return crmIDDTO{id}, err
	})
	registerDo(c, api, op("ChangeFollowUp", http.MethodPut, "/followups/{id}", "Change a follow-up's text, date or person"), func(ctx context.Context, in *withID[crmFollowUpWriteDTO]) error {
		_, err := c.PutFollowUp(ctx, FollowUp{ID: in.ID, What: in.Body.What, Due: in.Body.Due, Person: in.Body.Person})
		return err
	})
	registerDo(c, api, op("SetDone", http.MethodPost, "/followups/{id}/done", "Mark a follow-up as done, or not"), func(ctx context.Context, in *withID[crmDoneDTO]) error {
		return c.SetDone(ctx, in.ID, in.Body.Done)
	})
	registerDo(c, api, op("DeleteFollowUp", http.MethodDelete, "/followups/{id}", "Delete a follow-up"), func(ctx context.Context, in *idIn) error {
		return c.DeleteFollowUp(ctx, in.ID)
	})
}

// uploadRoute and the download are plain routes: Huma would read a whole
// upload into memory, and downloads need ranges.
func (c *CRM) uploadRoute(r chi.Router) {
	r.Post("/api/crm/files", func(w http.ResponseWriter, r *http.Request) {
		// Before the body: a stranger's file isn't read.
		if err := c.ws.Enter(r.Context()); err != nil {
			c.fail(w, r, err)
			return
		}
		if err := c.may(r.Context(), PermEdit); err != nil {
			c.fail(w, r, err)
			return
		}
		ups, form, err := files.Receive(w, r, files.UploadOptions{MaxBytes: MaxFileBytes, MaxFiles: maxFiles})
		if err != nil {
			files.WriteError(w, r, err)
			return
		}
		defer func() {
			for _, u := range ups {
				_ = u.Remove()
			}
		}()
		in := make([]FileIn, len(ups))
		for i, u := range ups {
			in[i] = FileIn{Name: u.Filename, Open: func() (io.ReadCloser, error) { return os.Open(u.Path) }} //nolint:gosec // Receive's own temporary file
		}
		if _, err := c.AddFiles(r.Context(), Entry{Customer: form["customer"], Deal: form["deal"], Text: form["text"]}, in); err != nil {
			c.fail(w, r, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	r.Get("/api/crm/files/{id}", func(w http.ResponseWriter, r *http.Request) {
		if err := c.ws.Enter(r.Context()); err != nil {
			c.fail(w, r, err)
			return
		}
		f, key, err := c.File(r.Context(), chi.URLParam(r, "id"))
		if err != nil {
			c.fail(w, r, err)
			return
		}
		// Pictures and PDF show in the browser. Everything else, HTML and
		// SVG included, is downloaded, so a file can't run scripts here.
		ct := files.ContentType(f.Name)
		inline := ct == "application/pdf" || (strings.HasPrefix(ct, "image/") && !strings.Contains(ct, "svg"))
		if !inline {
			ct = "application/octet-stream"
		}
		files.ServeFS(w, r, c.files.FS(), key, files.Options{Name: f.Name, Inline: inline, ContentType: ct, CacheControl: "private, no-cache"})
	})
}

// fail answers a plain route as the API does.
func (c *CRM) fail(w http.ResponseWriter, r *http.Request, err error) {
	status, detail := http.StatusInternalServerError, ""
	if se, ok := errors.AsType[huma.StatusError](c.ws.APIError(r.Context(), err)); ok {
		status, detail = se.GetStatus(), se.Error()
	} else {
		c.log.ErrorContext(r.Context(), "file request failed", "err", err)
	}
	problem.Write(w, r, problem.New(status, detail))
}
