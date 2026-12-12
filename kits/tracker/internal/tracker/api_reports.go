package tracker

import (
	"context"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/go-chi/chi/v5"

	"github.com/iszla/tegel/modules/openapi"
)

type (
	// ReportScopeDTO picks a report's tasks and dates.
	ReportScopeDTO struct {
		Filter FilterDTO `json:"filter,omitzero" doc:"the tasks; empty: all you can see"`
		From   string    `json:"from,omitempty" doc:"first day, YYYY-MM-DD (not for aging or planned vs. delivered)"`
		To     string    `json:"to,omitempty" doc:"last day, YYYY-MM-DD, at most 366 days on"`
	}
	// FlowDayDTO is the scope at the end of a day (UTC), per category.
	FlowDayDTO struct {
		Day    string             `json:"day"`
		Count  map[string]int     `json:"count"`
		Points map[string]float64 `json:"points"`
	}
	// CompletionDTO is a task first done in the range.
	CompletionDTO struct {
		TaskID    string    `json:"taskId"`
		Key       string    `json:"key"`
		Title     string    `json:"title"`
		Created   time.Time `json:"created"`
		Started   time.Time `json:"started" doc:"first left To do; the done time if it went straight to done"`
		Done      time.Time `json:"done"`
		CycleDays float64   `json:"cycleDays"`
		LeadDays  float64   `json:"leadDays"`
		Estimate  float64   `json:"estimate"`
	}
	// AgingDTO is a task in progress or blocked.
	AgingDTO struct {
		TaskID     string    `json:"taskId"`
		Key        string    `json:"key"`
		Title      string    `json:"title"`
		AssigneeID string    `json:"assigneeId"`
		Category   string    `json:"category" enum:"in_progress,blocked"`
		Since      time.Time `json:"since"`
		Days       float64   `json:"days"`
	}
	// PeriodResultDTO compares a period's start record with its end.
	PeriodResultDTO struct {
		PeriodID          string  `json:"periodId"`
		Name              string  `json:"name"`
		Start             string  `json:"start"`
		End               string  `json:"end"`
		Planned           int     `json:"planned"`
		PlannedDone       int     `json:"plannedDone"`
		PlannedPoints     float64 `json:"plannedPoints"`
		PlannedDonePoints float64 `json:"plannedDonePoints"`
		Added             int     `json:"added" doc:"came into the period after it started"`
		AddedDone         int     `json:"addedDone"`
		Dropped           int     `json:"dropped" doc:"planned, then moved out of the period"`
		AddedPoints       float64 `json:"addedPoints"`
		AddedDonePoints   float64 `json:"addedDonePoints"`
	}
	flowOut        struct{ Body []FlowDayDTO }
	completionsOut struct{ Body []CompletionDTO }
	agingOut       struct{ Body []AgingDTO }
	plannedOut     struct{ Body []PeriodResultDTO }
	scopeIn        struct{ Body ReportScopeDTO }
)

func byCategory[V int | float64](m map[Category]V) map[string]V {
	out := map[string]V{}
	for k, v := range m {
		out[string(k)] = v
	}
	return out
}

func (t *Tracker) registerReportAPI(api *openapi.API) {
	huma.Register(api, op("trackerReportFlow", http.MethodPost, "/reports/flow", "Tasks and points per category at the end of each day: cumulative flow and burnup"),
		handle(t, func(ctx context.Context, in *scopeIn) (*flowOut, error) {
			days, err := t.Flow(ctx, in.Body.Filter.filter(), in.Body.From, in.Body.To)
			out := &flowOut{Body: []FlowDayDTO{}}
			for _, d := range days {
				out.Body = append(out.Body, FlowDayDTO{Day: d.Day, Count: byCategory(d.Count), Points: byCategory(d.Points)})
			}
			return out, err
		}))
	huma.Register(api, op("trackerReportCompletions", http.MethodPost, "/reports/completions", "Tasks first done in the range: throughput, cycle and lead time"),
		handle(t, func(ctx context.Context, in *scopeIn) (*completionsOut, error) {
			list, err := t.Completions(ctx, in.Body.Filter.filter(), in.Body.From, in.Body.To)
			out := &completionsOut{Body: []CompletionDTO{}}
			for _, c := range list {
				out.Body = append(out.Body, CompletionDTO(c))
			}
			return out, err
		}))
	huma.Register(api, op("trackerReportAging", http.MethodPost, "/reports/aging", "Work in progress or blocked, oldest first"),
		handle(t, func(ctx context.Context, in *scopeIn) (*agingOut, error) {
			list, err := t.AgingWork(ctx, in.Body.Filter.filter())
			out := &agingOut{Body: []AgingDTO{}}
			for _, a := range list {
				out.Body = append(out.Body, AgingDTO{TaskID: a.TaskID, Key: a.Key, Title: a.Title, AssigneeID: a.AssigneeID, Category: string(a.Category), Since: a.Since, Days: a.Days})
			}
			return out, err
		}))
	huma.Register(api, op("trackerReportPlanned", http.MethodPost, "/reports/planned", "Planned against delivered for the last periods with a start record"),
		handle(t, func(ctx context.Context, in *scopeIn) (*plannedOut, error) {
			list, err := t.PlannedDelivered(ctx, in.Body.Filter.filter())
			out := &plannedOut{Body: []PeriodResultDTO{}}
			for _, r := range list {
				out.Body = append(out.Body, PeriodResultDTO(r))
			}
			return out, err
		}))
}

// csvRoute serves a project's worklogs as CSV (leads).
func (t *Tracker) csvRoute(r chi.Router) {
	r.Get("/api/tracker/projects/{ref}/worklogs.csv", func(w http.ResponseWriter, r *http.Request) {
		if !t.rawSignedIn(w, r) {
			return
		}
		q := r.URL.Query()
		ref, from, to := chi.URLParam(r, "ref"), q.Get("from"), q.Get("to")
		if _, err := t.WorklogSummary(r.Context(), ref, from, to); err != nil { // check before the headers go out
			t.rawError(w, r, err)
			return
		}
		w.Header().Set("Content-Type", "text/csv; charset=utf-8")
		w.Header().Set("Content-Disposition", `attachment; filename="worklogs-`+from+`-`+to+`.csv"`)
		w.Header().Set("Cache-Control", "private, no-cache")
		if err := t.WriteWorklogCSV(r.Context(), w, ref, from, to); err != nil {
			t.log.ErrorContext(r.Context(), "worklog csv", "err", err)
		}
	})
}
