package tracker

import (
	"context"
	"errors"
	"maps"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/iszla/tegel/modules/auth"
	"github.com/iszla/tegel/modules/authz"
	"github.com/iszla/tegel/modules/inbox"
	"github.com/iszla/tegel/modules/markdown"
	"github.com/iszla/tegel/modules/openapi"
	"github.com/iszla/tegel/modules/tenant"
)

// DTOs of the tracker API. They are the API's contract, separate from Task
// and Project.
type (
	// TypeDTO is a task type.
	TypeDTO struct {
		ID       string `json:"id"`
		Name     string `json:"name"`
		Icon     string `json:"icon"`
		Color    string `json:"color"`
		Level    int    `json:"level" doc:"a child's level is equal to or higher than its parent's"`
		Planning bool   `json:"planning"`
	}
	// StatusDTO is a status.
	StatusDTO struct {
		ID       string `json:"id"`
		Name     string `json:"name"`
		Category string `json:"category" enum:"todo,in_progress,blocked,done"`
	}
	// ProjectDTO is a project.
	ProjectDTO struct {
		ID       string    `json:"id"`
		Key      string    `json:"key"`
		Name     string    `json:"name"`
		Private  bool      `json:"private"`
		Archived bool      `json:"archived"`
		Created  time.Time `json:"created"`
		// Estimates is how the project's tasks are estimated.
		Estimates string `json:"estimates" enum:"points,sizes,none"`
		Worklogs  bool   `json:"worklogs" doc:"members log time on its epics"`
	}
	// NewProjectDTO creates a project.
	NewProjectDTO struct {
		Key     string `json:"key" pattern:"^[A-Za-z][A-Za-z0-9]{1,9}$" doc:"2-10 letters and digits; reserved forever"`
		Name    string `json:"name" minLength:"1" maxLength:"100"`
		Private bool   `json:"private,omitempty"`
	}
	// ProgressDTO is a subtree's progress as the caller may see it.
	ProgressDTO struct {
		Total      int            `json:"total"`
		Done       int            `json:"done"`
		Hidden     int            `json:"hidden" doc:"descendants in projects the caller can't see"`
		Points     float64        `json:"points"`
		DonePoints float64        `json:"donePoints"`
		ByCategory map[string]int `json:"byCategory"`
	}
	// TaskDTO is a task.
	TaskDTO struct {
		ID              string              `json:"id"`
		Key             string              `json:"key"`
		ProjectID       string              `json:"projectId"`
		TypeID          string              `json:"typeId"`
		ParentID        string              `json:"parentId" doc:"empty at the top level, or when parentHidden"`
		ParentHidden    bool                `json:"parentHidden,omitempty" doc:"the parent is in a project the caller can't see"`
		Title           string              `json:"title"`
		Description     string              `json:"description" doc:"markdown"`
		DescriptionHTML string              `json:"descriptionHtml,omitempty" doc:"rendered for the caller; only on single tasks"`
		StatusID        string              `json:"statusId"`
		Category        string              `json:"category" enum:"todo,in_progress,blocked,done"`
		AssigneeID      string              `json:"assigneeId"`
		ReporterID      string              `json:"reporterId"`
		Estimate        float64             `json:"estimate"`
		Archived        bool                `json:"archived"`
		Created         time.Time           `json:"created"`
		Updated         time.Time           `json:"updated"`
		Version         int64               `json:"version"`
		Progress        ProgressDTO         `json:"progress"`
		Fields          map[string][]string `json:"fields" doc:"custom field values the caller may see, by field id"`
		Size            string              `json:"size" doc:"in projects that estimate in sizes; estimate is then its value"`
		Blockers        int                 `json:"blockers" doc:"tasks blocking this one that aren't done, in any project"`
		Labels          []string            `json:"labels"`
		PeriodID        string              `json:"periodId" doc:"target period; empty: none"`
		Start           string              `json:"start" doc:"planned start, YYYY-MM-DD; empty: none"`
		Due             string              `json:"due" doc:"due date, YYYY-MM-DD; empty: none"`
	}
	// NewTaskDTO creates a task.
	NewTaskDTO struct {
		ProjectID   string              `json:"projectId,omitempty" doc:"default: the parent's project"`
		TypeID      string              `json:"typeId"`
		ParentID    string              `json:"parentId,omitempty" doc:"id or key"`
		Title       string              `json:"title" minLength:"1" maxLength:"300"`
		Description string              `json:"description,omitempty" maxLength:"100000" doc:"markdown"`
		StatusID    string              `json:"statusId,omitempty"`
		AssigneeID  string              `json:"assigneeId,omitempty"`
		Estimate    float64             `json:"estimate,omitempty" minimum:"0" doc:"in projects that estimate in points"`
		Size        string              `json:"size,omitempty" doc:"in projects that estimate in sizes"`
		Fields      map[string][]string `json:"fields,omitempty" doc:"custom field values by field id"`
		PeriodID    string              `json:"periodId,omitempty" doc:"target period"`
		Start       string              `json:"start,omitempty" doc:"planned start, YYYY-MM-DD"`
		Due         string              `json:"due,omitempty" doc:"due date, YYYY-MM-DD"`
	}
	// PatchDTO changes a task; absent fields stay.
	PatchDTO struct {
		Title       *string             `json:"title,omitempty" maxLength:"300"`
		Description *string             `json:"description,omitempty" maxLength:"100000"`
		StatusID    *string             `json:"statusId,omitempty"`
		AssigneeID  *string             `json:"assigneeId,omitempty" doc:"empty: unassigned"`
		TypeID      *string             `json:"typeId,omitempty"`
		ParentID    *string             `json:"parentId,omitempty" doc:"id or key; empty: top level"`
		ProjectID   *string             `json:"projectId,omitempty"`
		Estimate    *float64            `json:"estimate,omitempty" minimum:"0" doc:"in projects that estimate in points"`
		Size        *string             `json:"size,omitempty" doc:"in projects that estimate in sizes; empty clears it"`
		Fields      map[string][]string `json:"fields,omitempty" doc:"custom field values by field id; an empty list clears one"`
		PeriodID    *string             `json:"periodId,omitempty" doc:"target period; empty clears it"`
		Start       *string             `json:"start,omitempty" doc:"planned start, YYYY-MM-DD; empty clears it"`
		Due         *string             `json:"due,omitempty" doc:"due date, YYYY-MM-DD; empty clears it"`
	}
	// FilterDTO selects tasks: a leaf (field + values) or an op over children.
	FilterDTO struct {
		Op       string      `json:"op,omitempty" enum:"and,or,not"`
		Children []FilterDTO `json:"children,omitempty"`
		Field    string      `json:"field,omitempty" doc:"project, type, status, category, assignee, reporter, parent, descendant_of, text, id, or field:<id> (\"\" matches empty)"`
		Values   []string    `json:"values,omitempty"`
	}
	// QueryDTO lists tasks.
	QueryDTO struct {
		Filter   FilterDTO `json:"filter,omitzero"`
		Archived bool      `json:"archived,omitempty"`
		Limit    int       `json:"limit,omitempty" minimum:"0" maximum:"2000"`
		Offset   int       `json:"offset,omitempty" minimum:"0"`
	}
	// ChangeDTO is one change in a task's history.
	ChangeDTO struct {
		Seq      int64     `json:"seq"`
		Field    string    `json:"field"`
		Old      string    `json:"old"`
		New      string    `json:"new"`
		Actor    string    `json:"actor"`
		Time     time.Time `json:"time"`
		Category string    `json:"category"`
	}
	// PersonDTO is a user.
	PersonDTO struct {
		ID        string `json:"id"`
		Name      string `json:"name"`
		AvatarURL string `json:"avatarUrl,omitempty"`
	}

	// MeDTO is the signed-in user and what the UI should offer them.
	MeDTO struct {
		ID                string `json:"id"`
		Name              string `json:"name"`
		Admin             bool   `json:"admin" doc:"may manage statuses and members"`
		CanCreateProjects bool   `json:"canCreateProjects"`
	}
	meOut struct{ Body MeDTO }
	// SignInDTO is how to sign in. (Every kit in a service shares
	// one set of schema names, so kits must not use the same.)
	SignInDTO struct {
		URL string `json:"url" doc:"where to go to sign in, with return_to; empty: post username and password to /auth/login"`
	}
	signInOut struct{ Body SignInDTO }
	// ColumnDTO is a board column.
	ColumnDTO struct {
		Name     string   `json:"name" minLength:"1" maxLength:"60"`
		Statuses []string `json:"statuses" minItems:"1"`
	}
	// BoardDTO is a board: a filter plus columns of statuses.
	BoardDTO struct {
		ID        string      `json:"id" readOnly:"true"`
		ProjectID string      `json:"projectId" doc:"who may see and change the board; its filter may span any projects"`
		Name      string      `json:"name" minLength:"1" maxLength:"100"`
		Filter    FilterDTO   `json:"filter"`
		Columns   []ColumnDTO `json:"columns" minItems:"1" maxItems:"20"`
		GroupBy   string      `json:"groupBy,omitempty" enum:",assignee,parent,type"`
		DoneDays  int         `json:"doneDays,omitempty" minimum:"0" doc:"hide done tasks not updated for this many days (default 14; 0 on create means 14)"`
	}
	// ViewColumnDTO is a column with its cards.
	ViewColumnDTO struct {
		Name     string    `json:"name"`
		Statuses []string  `json:"statuses"`
		Fallback bool      `json:"fallback" doc:"holds tasks whose status isn't on the board"`
		Cards    []TaskDTO `json:"cards"`
	}
	// BoardViewDTO is a board screen's data.
	BoardViewDTO struct {
		Board     BoardDTO        `json:"board"`
		Columns   []ViewColumnDTO `json:"columns"`
		Seq       int64           `json:"seq" doc:"connect to /live with since=seq"`
		Truncated bool            `json:"truncated" doc:"more than 2000 cards matched"`
	}
	boardOut     struct{ Body BoardDTO }
	boardsOut    struct{ Body []BoardDTO }
	boardViewOut struct{ Body BoardViewDTO }

	// MemberDTO is a member of the tenant.
	MemberDTO struct {
		ID   string `json:"id"`
		Name string `json:"name" doc:"empty when the user system doesn't know them"`
	}
	// AccessDTO is a role a subject holds on a project.
	AccessDTO struct {
		Subject string `json:"subject" doc:"user:<id>, group:<id> or group:everyone"`
		Role    string `json:"role" doc:"a tracker role; empty removes the subject's roles"`
	}

	membersOut  struct{ Body []MemberDTO }
	accessOut   struct{ Body []AccessDTO }
	typesOut    struct{ Body []TypeDTO }
	statusesOut struct{ Body []StatusDTO }
	statusOut   struct{ Body StatusDTO }
	projectOut  struct{ Body ProjectDTO }
	projectsOut struct{ Body []ProjectDTO }
	taskOut     struct{ Body TaskDTO }
	tasksOut    struct{ Body []TaskDTO }
	historyOut  struct{ Body []ChangeDTO }
	peopleOut   struct{ Body []PersonDTO }
	refIn       struct {
		Ref string `path:"ref" doc:"id or key"`
	}
	archiveIn struct {
		Ref  string `path:"ref" doc:"id or key"`
		Body struct {
			Archived bool `json:"archived"`
		}
	}
)

func projectDTO(p Project) ProjectDTO {
	return ProjectDTO(p)
}

func taskDTO(t Task) TaskDTO {
	by := map[string]int{}
	for c, n := range t.Progress.ByCategory {
		by[string(c)] = n
	}
	return TaskDTO{
		ID: t.ID, Key: t.Key, ProjectID: t.ProjectID, TypeID: t.TypeID, ParentID: t.ParentID, ParentHidden: t.ParentHidden, Title: t.Title, Description: t.Description,
		StatusID: t.StatusID, Category: string(t.Category), AssigneeID: t.AssigneeID, ReporterID: t.ReporterID, Estimate: t.Estimate,
		Archived: t.Archived, Created: t.Created, Updated: t.Updated, Version: t.Version, Fields: fieldsOrEmpty(t.Fields), Size: t.Size, Blockers: t.Blockers, Labels: orEmpty(t.Labels),
		PeriodID: t.PeriodID, Start: t.Start, Due: t.Due,
		Progress: ProgressDTO{
			Total: t.Progress.Total, Done: t.Progress.Done, Hidden: t.Progress.Hidden,
			Points: t.Progress.Points, DonePoints: t.Progress.DonePoints, ByCategory: by,
		},
	}
}

func fieldsOrEmpty(f map[string][]string) map[string][]string {
	if f == nil {
		return map[string][]string{}
	}
	return f
}

func filterDTO(f Filter) FilterDTO {
	out := FilterDTO{Op: f.Op, Field: f.Field, Values: f.Values}
	for _, c := range f.Children {
		out.Children = append(out.Children, filterDTO(c))
	}
	return out
}

func boardDTO(b Board) BoardDTO {
	out := BoardDTO{ID: b.ID, ProjectID: b.ProjectID, Name: b.Name, Filter: filterDTO(b.Filter), GroupBy: b.GroupBy, DoneDays: b.DoneDays, Columns: []ColumnDTO{}}
	for _, c := range b.Columns {
		out.Columns = append(out.Columns, ColumnDTO(c))
	}
	return out
}

func (d BoardDTO) board() Board {
	b := Board{ID: d.ID, ProjectID: d.ProjectID, Name: d.Name, Filter: d.Filter.filter(), GroupBy: d.GroupBy, DoneDays: d.DoneDays}
	for _, c := range d.Columns {
		b.Columns = append(b.Columns, Column(c))
	}
	return b
}

func (f FilterDTO) filter() Filter {
	out := Filter{Op: f.Op, Field: f.Field, Values: f.Values}
	for _, c := range f.Children {
		out.Children = append(out.Children, c.filter())
	}
	return out
}

// apiError turns the tracker's errors into HTTP answers.
func apiError(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, ErrNotFound), errors.Is(err, inbox.ErrNotFound):
		return huma.Error404NotFound("not found")
	case errors.Is(err, ErrForbidden):
		return huma.Error403Forbidden("not allowed")
	case errors.Is(err, ErrInvalid), errors.Is(err, inbox.ErrInvalid):
		return huma.Error422UnprocessableEntity(err.Error())
	case errors.Is(err, ErrConflict):
		return huma.Error409Conflict(err.Error())
	}
	return err
}

// signedIn answers 404 without a tenant and 401 without a user.
func (t *Tracker) signedIn(ctx context.Context) error {
	if _, ok := tenant.Lookup(ctx); !ok {
		return huma.Error404NotFound("")
	}
	p, ok := auth.From(ctx)
	if !ok {
		return huma.Error401Unauthorized("sign in")
	}
	member, err := t.member(ctx, p)
	if err != nil {
		return apiError(err)
	}
	if !member {
		return huma.Error403Forbidden(errNotMember)
	}
	return nil
}

const errNotMember = "not a member of this tenant"

// member reports whether p belongs to the tenant: a user who is one of
// its members (authz membership), or an app with a grant in it. Anyone
// else signed in, such as another tenant's member in host or path mode,
// sees nothing of the tracker, not even its people, types or statuses.
func (t *Tracker) member(ctx context.Context, p *auth.Principal) (bool, error) {
	kind, id, _ := strings.Cut(authz.SubjectOf(p), ":")
	if kind == "user" {
		return t.az.IsMember(ctx, id)
	}
	scopes, all, err := t.az.Scopes(ctx, PermView)
	return all || len(scopes) > 0, err
}

// handle wraps a handler with the sign-in and membership check and error
// mapping.
func handle[I, O any](t *Tracker, fn func(ctx context.Context, in *I) (*O, error)) func(context.Context, *I) (*O, error) {
	return func(ctx context.Context, in *I) (*O, error) {
		if err := t.signedIn(ctx); err != nil {
			return nil, err
		}
		out, err := fn(ctx, in)
		return out, apiError(err)
	}
}

// taskURL is where the UI shows a task.
func taskURL(ctx context.Context, key string) string {
	return tenant.Prefix(ctx) + "/tracker/tasks/" + key
}

// renderDescription renders a task's markdown for the caller: mentions
// through People, references to tasks they can see as links.
func (t *Tracker) renderDescription(ctx context.Context, src string) (string, error) {
	return t.md.Render(ctx, src, markdown.Resolvers{
		People: func(ctx context.Context, ids []string) (map[string]markdown.Person, error) {
			people, err := t.people.Get(ctx, ids)
			if err != nil {
				return nil, err
			}
			out := make(map[string]markdown.Person, len(people))
			for id, p := range people {
				out[id] = markdown.Person{Name: p.Name}
			}
			return out, nil
		},
		References: func(ctx context.Context, keys []string) (map[string]markdown.Link, error) {
			out := map[string]markdown.Link{}
			for _, k := range keys {
				r, err := t.visible(ctx, t.db, tenant.From(ctx), k)
				if errors.Is(err, ErrNotFound) {
					continue
				}
				if err != nil {
					return nil, err
				}
				out[k] = markdown.Link{URL: taskURL(ctx, r.Key), Title: r.Title}
			}
			return out, nil
		},
	})
}

// op describes an operation under /api/tracker. POSTs create (201),
// except queries and reports.
func op(id, method, path, summary string) huma.Operation {
	o := huma.Operation{OperationID: id, Method: method, Path: "/api/tracker" + path, Summary: summary, Tags: []string{"tracker"}}
	if method == http.MethodPost && id != "trackerQueryTasks" && !strings.HasPrefix(path, "/reports/") {
		o.DefaultStatus = http.StatusCreated
	}
	return o
}

// noContent makes o answer 204.
func noContent(o huma.Operation) huma.Operation {
	o.DefaultStatus = http.StatusNoContent
	return o
}

func (t *Tracker) registerAPI(api *openapi.API) {
	t.registerFieldAPI(api)
	t.registerLinkAPI(api)
	t.registerEstimateAPI(api)
	t.registerCollabAPI(api)
	t.registerAttachmentAPI(api)
	t.registerViewAPI(api)
	t.registerPlanningAPI(api)
	t.registerWorklogAPI(api)
	t.registerReportAPI(api)
	t.registerAppAPI(api)

	huma.Register(api, op("trackerSignIn", http.MethodGet, "/signin", "How to sign in (public)"), func(context.Context, *struct{}) (*signInOut, error) {
		return &signInOut{Body: SignInDTO{URL: t.signInURL}}, nil
	})

	huma.Register(api, op("trackerMe", http.MethodGet, "/me", "The signed-in user"), handle(t, func(ctx context.Context, _ *struct{}) (*meOut, error) {
		me, err := t.Me(ctx)
		return &meOut{Body: MeDTO(me)}, err
	}))

	huma.Register(api, op("trackerTypes", http.MethodGet, "/types", "Task types"), handle(t, func(ctx context.Context, _ *struct{}) (*typesOut, error) {
		types, err := t.Types(ctx)
		out := &typesOut{Body: []TypeDTO{}}
		for _, ty := range types {
			out.Body = append(out.Body, TypeDTO(ty))
		}
		return out, err
	}))

	huma.Register(api, op("trackerStatuses", http.MethodGet, "/statuses", "Statuses"), handle(t, func(ctx context.Context, _ *struct{}) (*statusesOut, error) {
		statuses, err := t.Statuses(ctx)
		out := &statusesOut{Body: []StatusDTO{}}
		for _, s := range statuses {
			out.Body = append(out.Body, StatusDTO{ID: s.ID, Name: s.Name, Category: string(s.Category)})
		}
		return out, err
	}))

	huma.Register(api, op("trackerPutStatus", http.MethodPut, "/statuses/{id}", "Create or change a status; a new category applies to its tasks from now on (admins)"),
		handle(t, func(ctx context.Context, in *struct {
			ID   string `path:"id"`
			Body struct {
				Name     string `json:"name" minLength:"1" maxLength:"60"`
				Category string `json:"category" enum:"todo,in_progress,blocked,done"`
			}
		},
		) (*statusOut, error) {
			s := Status{ID: in.ID, Name: in.Body.Name, Category: Category(in.Body.Category)}
			if err := t.PutStatus(ctx, s); err != nil {
				return nil, err
			}
			return &statusOut{Body: StatusDTO{ID: s.ID, Name: s.Name, Category: string(s.Category)}}, nil
		}))

	huma.Register(api, op("trackerDeleteStatus", http.MethodDelete, "/statuses/{id}", "Delete a status no task uses (admins)"),
		handle(t, func(ctx context.Context, in *struct {
			ID string `path:"id"`
		},
		) (*struct{}, error) {
			return nil, t.DeleteStatus(ctx, in.ID)
		}))

	huma.Register(api, op("trackerProjects", http.MethodGet, "/projects", "Projects the caller can see"),
		handle(t, func(ctx context.Context, in *struct {
			Archived bool `query:"archived"`
		},
		) (*projectsOut, error) {
			projects, err := t.Projects(ctx, in.Archived)
			out := &projectsOut{Body: []ProjectDTO{}}
			for _, p := range projects {
				out.Body = append(out.Body, projectDTO(p))
			}
			return out, err
		}))

	huma.Register(api, op("trackerCreateProject", http.MethodPost, "/projects", "Create a project"),
		handle(t, func(ctx context.Context, in *struct{ Body NewProjectDTO }) (*projectOut, error) {
			p, err := t.CreateProject(ctx, NewProject{Key: in.Body.Key, Name: in.Body.Name, Private: in.Body.Private})
			return &projectOut{Body: projectDTO(p)}, err
		}))

	huma.Register(api, op("trackerProject", http.MethodGet, "/projects/{ref}", "A project, by id or key"),
		handle(t, func(ctx context.Context, in *refIn) (*projectOut, error) {
			p, err := t.Project(ctx, in.Ref)
			return &projectOut{Body: projectDTO(p)}, err
		}))

	huma.Register(api, op("trackerRenameProjectKey", http.MethodPut, "/projects/{ref}/key", "Change a project's key; old keys keep working"),
		handle(t, func(ctx context.Context, in *struct {
			Ref  string `path:"ref"`
			Body struct {
				Key string `json:"key"`
			}
		},
		) (*projectOut, error) {
			p, err := t.Project(ctx, in.Ref)
			if err != nil {
				return nil, err
			}
			if err := t.RenameProjectKey(ctx, p.ID, in.Body.Key); err != nil {
				return nil, err
			}
			p, err = t.Project(ctx, p.ID)
			return &projectOut{Body: projectDTO(p)}, err
		}))

	archiveOp := op("trackerArchiveProject", http.MethodPost, "/projects/{ref}/archive", "Archive or restore a project")
	archiveOp.DefaultStatus = http.StatusNoContent
	huma.Register(api, archiveOp, handle(t, func(ctx context.Context, in *archiveIn) (*struct{}, error) {
		p, err := t.Project(ctx, in.Ref)
		if err != nil {
			return nil, err
		}
		return nil, t.ArchiveProject(ctx, p.ID, in.Body.Archived)
	}))

	huma.Register(api, op("trackerBoards", http.MethodGet, "/boards", "Boards of projects the caller can see"),
		handle(t, func(ctx context.Context, _ *struct{}) (*boardsOut, error) {
			boards, err := t.Boards(ctx)
			out := &boardsOut{Body: []BoardDTO{}}
			for _, b := range boards {
				out.Body = append(out.Body, boardDTO(b))
			}
			return out, err
		}))

	huma.Register(api, op("trackerCreateBoard", http.MethodPost, "/boards", "Create a board (project leads)"),
		handle(t, func(ctx context.Context, in *struct{ Body BoardDTO }) (*boardOut, error) {
			d := in.Body
			b, err := t.CreateBoard(ctx, NewBoard{ProjectID: d.ProjectID, Name: d.Name, Filter: d.Filter.filter(), Columns: d.board().Columns, GroupBy: d.GroupBy, DoneDays: d.DoneDays})
			return &boardOut{Body: boardDTO(b)}, err
		}))

	huma.Register(api, op("trackerBoard", http.MethodGet, "/boards/{id}", "A board"),
		handle(t, func(ctx context.Context, in *struct {
			ID string `path:"id"`
		},
		) (*boardOut, error) {
			b, err := t.Board(ctx, in.ID)
			return &boardOut{Body: boardDTO(b)}, err
		}))

	huma.Register(api, op("trackerUpdateBoard", http.MethodPut, "/boards/{id}", "Change a board (project leads)"),
		handle(t, func(ctx context.Context, in *struct {
			ID   string `path:"id"`
			Body BoardDTO
		},
		) (*boardOut, error) {
			b := in.Body.board()
			b.ID = in.ID
			if err := t.UpdateBoard(ctx, b); err != nil {
				return nil, err
			}
			b, err := t.Board(ctx, in.ID)
			return &boardOut{Body: boardDTO(b)}, err
		}))

	huma.Register(api, op("trackerDeleteBoard", http.MethodDelete, "/boards/{id}", "Delete a board (project leads)"),
		handle(t, func(ctx context.Context, in *struct {
			ID string `path:"id"`
		},
		) (*struct{}, error) {
			return nil, t.DeleteBoard(ctx, in.ID)
		}))

	huma.Register(api, op("trackerBoardView", http.MethodGet, "/boards/{id}/view", "A board with its cards and the live sequence"),
		handle(t, func(ctx context.Context, in *struct {
			ID string `path:"id"`
		},
		) (*boardViewOut, error) {
			v, err := t.BoardView(ctx, in.ID)
			if err != nil {
				return nil, err
			}
			out := &boardViewOut{Body: BoardViewDTO{Board: boardDTO(v.Board), Seq: v.Seq, Truncated: v.Truncated, Columns: []ViewColumnDTO{}}}
			for _, c := range v.Columns {
				vc := ViewColumnDTO{Name: c.Name, Statuses: c.Statuses, Fallback: c.Fallback, Cards: []TaskDTO{}}
				for _, task := range c.Cards {
					vc.Cards = append(vc.Cards, taskDTO(task))
				}
				out.Body.Columns = append(out.Body.Columns, vc)
			}
			return out, nil
		}))

	huma.Register(api, op("trackerCreateTask", http.MethodPost, "/tasks", "Create a task"),
		handle(t, func(ctx context.Context, in *struct{ Body NewTaskDTO }) (*taskOut, error) {
			task, err := t.CreateTask(ctx, NewTask(in.Body))
			return &taskOut{Body: taskDTO(task)}, err
		}))

	huma.Register(api, op("trackerQueryTasks", http.MethodPost, "/tasks/query", "Tasks the caller can see that match a filter"),
		handle(t, func(ctx context.Context, in *struct{ Body QueryDTO }) (*tasksOut, error) {
			tasks, err := t.List(ctx, ListOptions{Filter: in.Body.Filter.filter(), Archived: in.Body.Archived, Limit: in.Body.Limit, Offset: in.Body.Offset})
			out := &tasksOut{Body: []TaskDTO{}}
			for _, task := range tasks {
				out.Body = append(out.Body, taskDTO(task))
			}
			return out, err
		}))

	huma.Register(api, op("trackerTask", http.MethodGet, "/tasks/{ref}", "A task, by id or key (current or old)"),
		handle(t, func(ctx context.Context, in *refIn) (*taskOut, error) {
			task, err := t.Task(ctx, in.Ref)
			if err != nil {
				return nil, err
			}
			out := &taskOut{Body: taskDTO(task)}
			out.Body.DescriptionHTML, err = t.renderDescription(ctx, task.Description)
			return out, err
		}))

	huma.Register(api, op("trackerUpdateTask", http.MethodPatch, "/tasks/{ref}", "Change a task"),
		handle(t, func(ctx context.Context, in *struct {
			Ref  string `path:"ref"`
			Body PatchDTO
		},
		) (*taskOut, error) {
			task, err := t.Update(ctx, in.Ref, Patch(in.Body))
			if err != nil {
				return nil, err
			}
			task, err = t.Task(ctx, task.ID)
			return &taskOut{Body: taskDTO(task)}, err
		}))

	archiveTask := op("trackerArchiveTask", http.MethodPost, "/tasks/{ref}/archive", "Archive or restore a task and its subtree")
	archiveTask.DefaultStatus = http.StatusNoContent
	huma.Register(api, archiveTask, handle(t, func(ctx context.Context, in *archiveIn) (*struct{}, error) {
		return nil, t.Archive(ctx, in.Ref, in.Body.Archived)
	}))

	huma.Register(api, op("trackerTaskHistory", http.MethodGet, "/tasks/{ref}/history", "A task's changes, oldest first"),
		handle(t, func(ctx context.Context, in *refIn) (*historyOut, error) {
			changes, err := t.History(ctx, in.Ref)
			out := &historyOut{Body: []ChangeDTO{}}
			for _, c := range changes {
				out.Body = append(out.Body, ChangeDTO{Seq: c.Seq, Field: c.Field, Old: c.Old, New: c.New, Actor: c.Actor, Time: c.Time, Category: string(c.Category)})
			}
			return out, err
		}))

	huma.Register(api, op("trackerMembers", http.MethodGet, "/members", "Members of the tenant (admins)"),
		handle(t, func(ctx context.Context, _ *struct{}) (*membersOut, error) {
			members, err := t.Members(ctx)
			out := &membersOut{Body: []MemberDTO{}}
			for _, m := range members {
				out.Body = append(out.Body, MemberDTO(m))
			}
			return out, err
		}))

	huma.Register(api, noContent(op("trackerAddMember", http.MethodPost, "/members", "Add a member (admins)")),
		handle(t, func(ctx context.Context, in *struct {
			Body struct {
				ID string `json:"id" minLength:"1"`
			}
		},
		) (*struct{}, error) {
			return nil, t.AddMember(ctx, in.Body.ID)
		}))

	huma.Register(api, op("trackerRemoveMember", http.MethodDelete, "/members/{id}", "Remove a member and their roles (admins)"),
		handle(t, func(ctx context.Context, in *struct {
			ID string `path:"id"`
		},
		) (*struct{}, error) {
			return nil, t.RemoveMember(ctx, in.ID)
		}))

	huma.Register(api, op("trackerProjectAccess", http.MethodGet, "/projects/{ref}/access", "Roles held on a project (leads)"),
		handle(t, func(ctx context.Context, in *refIn) (*accessOut, error) {
			p, err := t.Project(ctx, in.Ref)
			if err != nil {
				return nil, err
			}
			access, err := t.ProjectAccess(ctx, p.ID)
			out := &accessOut{Body: []AccessDTO{}}
			for _, a := range access {
				out.Body = append(out.Body, AccessDTO(a))
			}
			return out, err
		}))

	huma.Register(api, noContent(op("trackerSetProjectRole", http.MethodPut, "/projects/{ref}/access", "Give a subject a role on a project, replacing its roles there (leads)")),
		handle(t, func(ctx context.Context, in *struct {
			Ref  string `path:"ref"`
			Body AccessDTO
		},
		) (*struct{}, error) {
			p, err := t.Project(ctx, in.Ref)
			if err != nil {
				return nil, err
			}
			return nil, t.SetProjectRole(ctx, p.ID, in.Body.Subject, in.Body.Role)
		}))

	huma.Register(api, op("trackerPeople", http.MethodGet, "/people", "Find people by name, or look them up by id"),
		handle(t, func(ctx context.Context, in *struct {
			Q   string   `query:"q" maxLength:"100"`
			IDs []string `query:"ids" maxItems:"200" doc:"look these up instead of searching"`
		},
		) (*peopleOut, error) {
			out := &peopleOut{Body: []PersonDTO{}}
			if len(in.IDs) > 0 {
				found, err := t.people.Get(ctx, in.IDs)
				if err != nil {
					return nil, err
				}
				apps, err := t.appPeople(ctx, in.IDs)
				maps.Copy(found, apps)
				ids := slices.Sorted(maps.Keys(found))
				for _, id := range ids {
					out.Body = append(out.Body, PersonDTO(found[id]))
				}
				return out, err
			}
			people, err := t.searchMembers(ctx, in.Q, 20)
			for _, p := range people {
				out.Body = append(out.Body, PersonDTO(p))
			}
			return out, err
		}))
}
