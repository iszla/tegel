package tracker

import (
	"context"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/iszla/tegel/modules/openapi"
)

func orEmpty(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

type (
	// CommentDTO is a comment on a task.
	CommentDTO struct {
		ID         string     `json:"id"`
		TaskID     string     `json:"taskId"`
		ParentID   string     `json:"parentId" doc:"the top-level comment this replies to, or empty"`
		Author     string     `json:"author"`
		Automation string     `json:"automation,omitempty" doc:"The automation that did it, in that user's name"`
		Body       string     `json:"body" doc:"markdown; empty once deleted"`
		HTML       string     `json:"html" doc:"rendered for the caller"`
		Created    time.Time  `json:"created"`
		Edited     *time.Time `json:"edited,omitempty"`
		Deleted    bool       `json:"deleted"`
	}
	commentOut  struct{ Body CommentDTO }
	commentsOut struct{ Body []CommentDTO }
	// NewCommentDTO adds a comment.
	NewCommentDTO struct {
		ParentID string `json:"parentId,omitempty" doc:"a top-level comment to reply to"`
		Body     string `json:"body" minLength:"1" maxLength:"65536" doc:"markdown"`
	}
	// WatchersDTO are a task's watchers.
	WatchersDTO struct {
		Watchers []string `json:"watchers"`
		Watching bool     `json:"watching" doc:"whether the caller watches it"`
	}
	watchersOut struct{ Body WatchersDTO }
	// LabelsDTO sets a task's labels.
	LabelsDTO struct {
		Labels []string `json:"labels" maxItems:"20"`
	}
	// LabelCountDTO is a label in use.
	LabelCountDTO struct {
		Label string `json:"label"`
		Count int    `json:"count"`
	}
	labelsOut struct{ Body []LabelCountDTO }
)

func commentDTO(c Comment) CommentDTO {
	d := CommentDTO{ID: c.ID, TaskID: c.TaskID, ParentID: c.ParentID, Author: c.Author, Automation: c.Automation, Body: c.Body, HTML: c.HTML, Created: c.Created, Deleted: c.Deleted}
	if !c.Edited.IsZero() {
		d.Edited = &c.Edited
	}
	return d
}

func (t *Tracker) registerCollabAPI(api *openapi.API) {
	huma.Register(api, op("trackerComments", http.MethodGet, "/tasks/{ref}/comments", "A task's comments, oldest first"),
		handle(t, func(ctx context.Context, in *refIn) (*commentsOut, error) {
			list, err := t.Comments(ctx, in.Ref)
			out := &commentsOut{Body: []CommentDTO{}}
			for _, c := range list {
				out.Body = append(out.Body, commentDTO(c))
			}
			return out, err
		}))
	huma.Register(api, op("trackerAddComment", http.MethodPost, "/tasks/{ref}/comments", "Comment on a task (editors of the task)"),
		handle(t, func(ctx context.Context, in *struct {
			Ref  string `path:"ref"`
			Body NewCommentDTO
		},
		) (*commentOut, error) {
			c, err := t.AddComment(ctx, in.Ref, NewComment(in.Body))
			return &commentOut{Body: commentDTO(c)}, err
		}))
	huma.Register(api, op("trackerEditComment", http.MethodPatch, "/comments/{id}", "Edit your comment"),
		handle(t, func(ctx context.Context, in *struct {
			ID   string `path:"id"`
			Body struct {
				Body string `json:"body" minLength:"1" maxLength:"65536"`
			}
		},
		) (*commentOut, error) {
			c, err := t.EditComment(ctx, in.ID, in.Body.Body)
			return &commentOut{Body: commentDTO(c)}, err
		}))
	huma.Register(api, noContent(op("trackerDeleteComment", http.MethodDelete, "/comments/{id}", "Delete your comment (leads: any comment)")),
		handle(t, func(ctx context.Context, in *idIn) (*struct{}, error) {
			return nil, t.DeleteComment(ctx, in.ID)
		}))

	huma.Register(api, op("trackerWatchers", http.MethodGet, "/tasks/{ref}/watchers", "A task's watchers"),
		handle(t, func(ctx context.Context, in *refIn) (*watchersOut, error) {
			w, err := t.Watchers(ctx, in.Ref)
			me := actor(ctx)
			watching := false
			for _, u := range w {
				watching = watching || u == me
			}
			return &watchersOut{Body: WatchersDTO{Watchers: orEmpty(w), Watching: watching}}, err
		}))
	huma.Register(api, noContent(op("trackerWatch", http.MethodPut, "/tasks/{ref}/watch", "Watch a task")),
		handle(t, func(ctx context.Context, in *refIn) (*struct{}, error) {
			return nil, t.Watch(ctx, in.Ref)
		}))
	huma.Register(api, noContent(op("trackerUnwatch", http.MethodDelete, "/tasks/{ref}/watch", "Stop watching a task")),
		handle(t, func(ctx context.Context, in *refIn) (*struct{}, error) {
			return nil, t.Unwatch(ctx, in.Ref)
		}))

	huma.Register(api, noContent(op("trackerSetLabels", http.MethodPut, "/tasks/{ref}/labels", "Replace a task's labels (editors of the task)")),
		handle(t, func(ctx context.Context, in *struct {
			Ref  string `path:"ref"`
			Body LabelsDTO
		},
		) (*struct{}, error) {
			return nil, t.SetLabels(ctx, in.Ref, in.Body.Labels)
		}))
	huma.Register(api, op("trackerLabels", http.MethodGet, "/labels", "Labels on tasks you can see, most used first"),
		handle(t, func(ctx context.Context, _ *struct{}) (*labelsOut, error) {
			list, err := t.Labels(ctx)
			out := &labelsOut{Body: []LabelCountDTO{}}
			for _, l := range list {
				out.Body = append(out.Body, LabelCountDTO(l))
			}
			return out, err
		}))
}

type (
	// SavedViewDTO is a named list view; query is the list's URL query.
	SavedViewDTO struct {
		ID        string    `json:"id" readOnly:"true"`
		Name      string    `json:"name" minLength:"1" maxLength:"80"`
		Scope     string    `json:"scope" enum:"personal,project,tenant"`
		Owner     string    `json:"owner" readOnly:"true"`
		ProjectID string    `json:"projectId,omitempty" doc:"for project views"`
		Query     string    `json:"query" maxLength:"4096"`
		Created   time.Time `json:"created" readOnly:"true"`
	}
	savedViewOut  struct{ Body SavedViewDTO }
	savedViewsOut struct{ Body []SavedViewDTO }
)

func (t *Tracker) registerViewAPI(api *openapi.API) {
	huma.Register(api, op("trackerSavedViews", http.MethodGet, "/views", "Saved views you can see"),
		handle(t, func(ctx context.Context, _ *struct{}) (*savedViewsOut, error) {
			list, err := t.SavedViews(ctx)
			out := &savedViewsOut{Body: []SavedViewDTO{}}
			for _, v := range list {
				out.Body = append(out.Body, SavedViewDTO(v))
			}
			return out, err
		}))
	huma.Register(api, op("trackerSaveView", http.MethodPost, "/views", "Save a view (project: leads; tenant: admins)"),
		handle(t, func(ctx context.Context, in *struct{ Body SavedViewDTO }) (*savedViewOut, error) {
			v, err := t.SaveView(ctx, SavedView(in.Body))
			return &savedViewOut{Body: SavedViewDTO(v)}, err
		}))
	huma.Register(api, noContent(op("trackerDeleteView", http.MethodDelete, "/views/{id}", "Delete a saved view")),
		handle(t, func(ctx context.Context, in *idIn) (*struct{}, error) {
			return nil, t.DeleteView(ctx, in.ID)
		}))
}
