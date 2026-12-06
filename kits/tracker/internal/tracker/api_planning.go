package tracker

import (
	"context"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/iszla/tegel/modules/openapi"
)

type (
	// PeriodDTO is a planning period; start and end are inclusive dates.
	PeriodDTO struct {
		ID      string     `json:"id" readOnly:"true"`
		Name    string     `json:"name" minLength:"1" maxLength:"80"`
		Start   string     `json:"start" doc:"YYYY-MM-DD"`
		End     string     `json:"end" doc:"YYYY-MM-DD, inclusive"`
		Started *time.Time `json:"started,omitempty" readOnly:"true" doc:"when the period-start record was taken"`
	}
	// ProjectLoadDTO is a project's share of a period.
	ProjectLoadDTO struct {
		ProjectID string  `json:"projectId"`
		Tasks     int     `json:"tasks"`
		Committed float64 `json:"committed" doc:"points targeting the period"`
		Done      float64 `json:"done" doc:"of those, points done"`
		Capacity  float64 `json:"capacity" doc:"advisory: points finished per day in up to three earlier periods, times this period's days; 0 without history"`
	}
	// PlanDTO is a period's planning view.
	PlanDTO struct {
		Period   PeriodDTO        `json:"period"`
		Tasks    []TaskDTO        `json:"tasks"`
		Projects []ProjectLoadDTO `json:"projects"`
		Late     []string         `json:"late" doc:"ids of tasks due after the period ends"`
	}
	// StartEntryDTO is a task that was in a period when it started.
	StartEntryDTO struct {
		TaskID    string  `json:"taskId"`
		ProjectID string  `json:"projectId"`
		Estimate  float64 `json:"estimate"`
	}
	periodsOut struct{ Body []PeriodDTO }
	periodOut  struct{ Body PeriodDTO }
	planOut    struct{ Body PlanDTO }
	startOut   struct{ Body []StartEntryDTO }
)

func periodDTO(p Period) PeriodDTO {
	out := PeriodDTO{ID: p.ID, Name: p.Name, Start: p.Start, End: p.End}
	if !p.Started.IsZero() {
		out.Started = &p.Started
	}
	return out
}

func (t *Tracker) registerPlanningAPI(api *openapi.API) {
	huma.Register(api, op("trackerPeriods", http.MethodGet, "/periods", "Planning periods, by start"),
		handle(t, func(ctx context.Context, _ *struct{}) (*periodsOut, error) {
			list, err := t.Periods(ctx)
			out := &periodsOut{Body: []PeriodDTO{}}
			for _, p := range list {
				out.Body = append(out.Body, periodDTO(p))
			}
			return out, err
		}))
	huma.Register(api, op("trackerCreatePeriod", http.MethodPost, "/periods", "Add a period before the first or after the last (admins)"),
		handle(t, func(ctx context.Context, in *struct{ Body PeriodDTO }) (*periodOut, error) {
			p, err := t.CreatePeriod(ctx, NewPeriod{Name: in.Body.Name, Start: in.Body.Start, End: in.Body.End})
			return &periodOut{Body: periodDTO(p)}, err
		}))
	huma.Register(api, op("trackerRenamePeriod", http.MethodPatch, "/periods/{id}", "Rename a period (admins)"),
		handle(t, func(ctx context.Context, in *struct {
			ID   string `path:"id"`
			Body struct {
				Name string `json:"name" minLength:"1" maxLength:"80"`
			}
		},
		) (*periodOut, error) {
			p, err := t.RenamePeriod(ctx, in.ID, in.Body.Name)
			return &periodOut{Body: periodDTO(p)}, err
		}))
	huma.Register(api, noContent(op("trackerDeletePeriod", http.MethodDelete, "/periods/{id}", "Delete the first or last period, if no task targets it (admins)")),
		handle(t, func(ctx context.Context, in *idIn) (*struct{}, error) {
			return nil, t.DeletePeriod(ctx, in.ID)
		}))
	huma.Register(api, op("trackerPlan", http.MethodGet, "/periods/{id}/plan", "A period's tasks, committed points and capacity per project"),
		handle(t, func(ctx context.Context, in *idIn) (*planOut, error) {
			p, err := t.Plan(ctx, in.ID)
			if err != nil {
				return nil, err
			}
			out := PlanDTO{Period: periodDTO(p.Period), Tasks: []TaskDTO{}, Projects: []ProjectLoadDTO{}, Late: []string{}}
			for _, task := range p.Tasks {
				out.Tasks = append(out.Tasks, taskDTO(task))
				if p.Late[task.ID] {
					out.Late = append(out.Late, task.ID)
				}
			}
			for _, l := range p.Projects {
				out.Projects = append(out.Projects, ProjectLoadDTO(l))
			}
			return &planOut{Body: out}, nil
		}))
	huma.Register(api, op("trackerTakePeriodStart", http.MethodPost, "/periods/{id}/start", "Take or retake a started period's start record now (admins)"),
		handle(t, func(ctx context.Context, in *idIn) (*periodOut, error) {
			p, err := t.TakePeriodStart(ctx, in.ID)
			return &periodOut{Body: periodDTO(p)}, err
		}))
	huma.Register(api, op("trackerPeriodStart", http.MethodGet, "/periods/{id}/start", "The tasks that were in a period when it started"),
		handle(t, func(ctx context.Context, in *idIn) (*startOut, error) {
			list, err := t.PeriodStart(ctx, in.ID)
			out := &startOut{Body: []StartEntryDTO{}}
			for _, e := range list {
				out.Body = append(out.Body, StartEntryDTO(e))
			}
			return out, err
		}))
}
