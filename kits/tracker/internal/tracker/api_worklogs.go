package tracker

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/iszla/tegel/modules/openapi"
)

type (
	// WorklogDTO is one person's time on an epic, or on no epic in a
	// project, on one day.
	WorklogDTO struct {
		UserID    string `json:"userId" readOnly:"true"`
		Day       string `json:"day" doc:"YYYY-MM-DD"`
		TaskID    string `json:"taskId,omitempty" doc:"the epic (id or key); empty: no epic"`
		ProjectID string `json:"projectId,omitempty" doc:"for no-epic time; set from the epic otherwise"`
		Minutes   int    `json:"minutes" minimum:"0" maximum:"1440" doc:"0 removes the entry"`
	}
	worklogsOut struct{ Body []WorklogDTO }
	rangeIn     struct {
		From string `query:"from" required:"true" doc:"first day, YYYY-MM-DD"`
		To   string `query:"to" required:"true" doc:"last day, YYYY-MM-DD, at most 366 days on"`
	}
	totalOut struct {
		Body struct {
			Minutes int `json:"minutes"`
		}
	}
)

func worklogsDTO(list []WorklogEntry, err error) (*worklogsOut, error) {
	out := &worklogsOut{Body: []WorklogDTO{}}
	for _, e := range list {
		out.Body = append(out.Body, WorklogDTO(e))
	}
	return out, err
}

func (t *Tracker) registerWorklogAPI(api *openapi.API) {
	huma.Register(api, noContent(op("trackerSetProjectWorklogs", http.MethodPut, "/projects/{ref}/worklogs", "Switch time logging on or off (leads)")),
		handle(t, func(ctx context.Context, in *struct {
			Ref  string `path:"ref"`
			Body struct {
				Worklogs bool `json:"worklogs"`
			}
		},
		) (*struct{}, error) {
			return nil, t.SetProjectWorklogs(ctx, in.Ref, in.Body.Worklogs)
		}))
	huma.Register(api, noContent(op("trackerLogTime", http.MethodPut, "/worklogs", "Set your time on an epic, or on no epic in a project, for a day")),
		handle(t, func(ctx context.Context, in *struct{ Body WorklogDTO }) (*struct{}, error) {
			b := in.Body
			return nil, t.LogTime(ctx, WorklogEntry{Day: b.Day, TaskID: b.TaskID, ProjectID: b.ProjectID, Minutes: b.Minutes})
		}))
	huma.Register(api, op("trackerMyWorklogs", http.MethodGet, "/worklogs/mine", "Your time, by day"),
		handle(t, func(ctx context.Context, in *rangeIn) (*worklogsOut, error) {
			return worklogsDTO(t.MyWorklogs(ctx, in.From, in.To))
		}))
	huma.Register(api, op("trackerProjectWorklogs", http.MethodGet, "/projects/{ref}/worklogs", "Everyone's time in a project (leads)"),
		handle(t, func(ctx context.Context, in *struct {
			Ref  string `path:"ref"`
			From string `query:"from" required:"true" doc:"first day, YYYY-MM-DD"`
			To   string `query:"to" required:"true" doc:"last day, YYYY-MM-DD, at most 366 days on"`
		},
		) (*worklogsOut, error) {
			return worklogsDTO(t.WorklogSummary(ctx, in.Ref, in.From, in.To))
		}))
	huma.Register(api, op("trackerWorklogTotal", http.MethodGet, "/tasks/{ref}/worklogs/total", "Minutes everyone logged on an epic"),
		handle(t, func(ctx context.Context, in *struct {
			Ref string `path:"ref"`
		},
		) (*totalOut, error) {
			n, err := t.WorklogTotal(ctx, in.Ref)
			out := &totalOut{}
			out.Body.Minutes = n
			return out, err
		}))
}
