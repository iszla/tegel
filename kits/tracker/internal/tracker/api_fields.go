package tracker

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/iszla/tegel/modules/openapi"
)

type (
	// FieldGroupDTO groups fields for access.
	FieldGroupDTO struct {
		ID         string `json:"id" readOnly:"true"`
		Name       string `json:"name" minLength:"1" maxLength:"100"`
		Restricted bool   `json:"restricted" doc:"only those given a role on fieldgroup:<id> see its fields"`
	}
	// FieldDTO is a project's custom field.
	FieldDTO struct {
		ID        string   `json:"id" readOnly:"true"`
		ProjectID string   `json:"projectId" readOnly:"true"`
		GroupID   string   `json:"groupId,omitempty" doc:"empty: everyone who sees the task sees the field"`
		Name      string   `json:"name" minLength:"1" maxLength:"100"`
		Kind      string   `json:"kind" enum:"text,number,select,multi_select,date,person,url" doc:"can't change"`
		Options   []string `json:"options,omitempty" maxItems:"200" doc:"for selects, in order"`
		TypeIDs   []string `json:"typeIds,omitempty" doc:"only these types have the field; empty: all"`
		Position  int      `json:"position,omitempty"`
	}
	// PrefsDTO is a user's preferences for a view, as the app keeps them.
	PrefsDTO struct {
		Prefs json.RawMessage `json:"prefs" doc:"any JSON, at most 16 KiB; null when unset"`
	}
	prefsOut struct{ Body PrefsDTO }
	viewIn   struct {
		View string `path:"view" pattern:"^[a-z0-9][a-z0-9:_-]{0,79}$" doc:"e.g. list, detail, board:<id>"`
	}
	fieldGroupOut  struct{ Body FieldGroupDTO }
	fieldGroupsOut struct{ Body []FieldGroupDTO }
	fieldOut       struct{ Body FieldDTO }
	fieldsOut      struct{ Body []FieldDTO }
	idIn           struct {
		ID string `path:"id"`
	}
)

func (t *Tracker) registerFieldAPI(api *openapi.API) {
	huma.Register(api, op("trackerViewPrefs", http.MethodGet, "/prefs/{view}", "The caller's preferences for a view"),
		handle(t, func(ctx context.Context, in *viewIn) (*prefsOut, error) {
			p, err := t.ViewPrefs(ctx, in.View)
			if p == "" {
				p = "null"
			}
			return &prefsOut{Body: PrefsDTO{Prefs: json.RawMessage(p)}}, err
		}))

	huma.Register(api, noContent(op("trackerSetViewPrefs", http.MethodPut, "/prefs/{view}", "Store the caller's preferences for a view")),
		handle(t, func(ctx context.Context, in *struct {
			View string `path:"view" pattern:"^[a-z0-9][a-z0-9:_-]{0,79}$"`
			Body PrefsDTO
		},
		) (*struct{}, error) {
			return nil, t.SetViewPrefs(ctx, in.View, string(in.Body.Prefs))
		}))

	huma.Register(api, op("trackerFieldGroups", http.MethodGet, "/field-groups", "Field groups whose fields the caller may see"),
		handle(t, func(ctx context.Context, _ *struct{}) (*fieldGroupsOut, error) {
			groups, err := t.FieldGroups(ctx)
			out := &fieldGroupsOut{Body: []FieldGroupDTO{}}
			for _, g := range groups {
				out.Body = append(out.Body, FieldGroupDTO(g))
			}
			return out, err
		}))

	huma.Register(api, op("trackerCreateFieldGroup", http.MethodPost, "/field-groups", "Create a field group (admins)"),
		handle(t, func(ctx context.Context, in *struct{ Body FieldGroupDTO }) (*fieldGroupOut, error) {
			in.Body.ID = ""
			g, err := t.PutFieldGroup(ctx, FieldGroup(in.Body))
			return &fieldGroupOut{Body: FieldGroupDTO(g)}, err
		}))

	huma.Register(api, op("trackerUpdateFieldGroup", http.MethodPut, "/field-groups/{id}", "Rename or (un)restrict a field group (admins)"),
		handle(t, func(ctx context.Context, in *struct {
			ID   string `path:"id"`
			Body FieldGroupDTO
		},
		) (*fieldGroupOut, error) {
			in.Body.ID = in.ID
			g, err := t.PutFieldGroup(ctx, FieldGroup(in.Body))
			return &fieldGroupOut{Body: FieldGroupDTO(g)}, err
		}))

	huma.Register(api, noContent(op("trackerDeleteFieldGroup", http.MethodDelete, "/field-groups/{id}", "Delete an unused field group (admins)")),
		handle(t, func(ctx context.Context, in *idIn) (*struct{}, error) {
			return nil, t.DeleteFieldGroup(ctx, in.ID)
		}))

	huma.Register(api, op("trackerFieldGroupAccess", http.MethodGet, "/field-groups/{id}/access", "Roles held on a field group (admins)"),
		handle(t, func(ctx context.Context, in *idIn) (*accessOut, error) {
			access, err := t.FieldGroupAccess(ctx, in.ID)
			out := &accessOut{Body: []AccessDTO{}}
			for _, a := range access {
				out.Body = append(out.Body, AccessDTO(a))
			}
			return out, err
		}))

	huma.Register(api, noContent(op("trackerSetFieldGroupRole", http.MethodPut, "/field-groups/{id}/access", "Give a subject a role on a field group (admins)")),
		handle(t, func(ctx context.Context, in *struct {
			ID   string `path:"id"`
			Body AccessDTO
		},
		) (*struct{}, error) {
			return nil, t.SetFieldGroupRole(ctx, in.ID, in.Body.Subject, in.Body.Role)
		}))

	huma.Register(api, op("trackerFields", http.MethodGet, "/projects/{ref}/fields", "A project's fields that the caller may see"),
		handle(t, func(ctx context.Context, in *refIn) (*fieldsOut, error) {
			p, err := t.Project(ctx, in.Ref)
			if err != nil {
				return nil, err
			}
			fields, err := t.Fields(ctx, p.ID)
			out := &fieldsOut{Body: []FieldDTO{}}
			for _, f := range fields {
				out.Body = append(out.Body, FieldDTO(f))
			}
			return out, err
		}))

	huma.Register(api, op("trackerCreateField", http.MethodPost, "/projects/{ref}/fields", "Add a field to a project (leads)"),
		handle(t, func(ctx context.Context, in *struct {
			Ref  string `path:"ref"`
			Body FieldDTO
		},
		) (*fieldOut, error) {
			p, err := t.Project(ctx, in.Ref)
			if err != nil {
				return nil, err
			}
			f := Field(in.Body)
			f.ProjectID = p.ID
			f, err = t.CreateField(ctx, f)
			return &fieldOut{Body: FieldDTO(f)}, err
		}))

	huma.Register(api, noContent(op("trackerUpdateField", http.MethodPut, "/fields/{id}", "Change a field (leads)")),
		handle(t, func(ctx context.Context, in *struct {
			ID   string `path:"id"`
			Body FieldDTO
		},
		) (*struct{}, error) {
			f := Field(in.Body)
			f.ID = in.ID
			return nil, t.UpdateField(ctx, f)
		}))

	huma.Register(api, noContent(op("trackerArchiveField", http.MethodPost, "/fields/{id}/archive", "Archive a field (leads)")),
		handle(t, func(ctx context.Context, in *idIn) (*struct{}, error) {
			return nil, t.ArchiveField(ctx, in.ID)
		}))
}

type (
	// LinkDTO is a link as seen from a task.
	LinkDTO struct {
		Kind   string `json:"kind" enum:"blocks,blocked_by,relates,duplicates,duplicated_by"`
		TaskID string `json:"taskId" doc:"the other task; an id or key when linking"`
	}
	// LinksDTO are a task's links to tasks the caller can see.
	LinksDTO struct {
		Links  []LinkDTO `json:"links"`
		Hidden int       `json:"hidden" doc:"links to tasks the caller can't see"`
	}
	linksOut struct{ Body LinksDTO }
)

func (t *Tracker) registerLinkAPI(api *openapi.API) {
	huma.Register(api, op("trackerTaskLinks", http.MethodGet, "/tasks/{ref}/links", "A task's links"),
		handle(t, func(ctx context.Context, in *refIn) (*linksOut, error) {
			l, err := t.Links(ctx, in.Ref)
			out := &linksOut{Body: LinksDTO{Links: []LinkDTO{}, Hidden: l.Hidden}}
			for _, x := range l.Links {
				out.Body.Links = append(out.Body.Links, LinkDTO(x))
			}
			return out, err
		}))

	huma.Register(api, noContent(op("trackerLinkTask", http.MethodPost, "/tasks/{ref}/links", "Link a task to another (editors of the task)")),
		handle(t, func(ctx context.Context, in *struct {
			Ref  string `path:"ref"`
			Body LinkDTO
		},
		) (*struct{}, error) {
			return nil, t.Link(ctx, in.Ref, in.Body.Kind, in.Body.TaskID)
		}))

	huma.Register(api, noContent(op("trackerUnlinkTask", http.MethodDelete, "/tasks/{ref}/links/{kind}/{other}", "Remove a link (editors of the task)")),
		handle(t, func(ctx context.Context, in *struct {
			Ref   string `path:"ref"`
			Kind  string `path:"kind"`
			Other string `path:"other"`
		},
		) (*struct{}, error) {
			return nil, t.Unlink(ctx, in.Ref, in.Kind, in.Other)
		}))
}

type (
	// SizeDTO is a T-shirt size and its value in points.
	SizeDTO struct {
		ID    string  `json:"id" pattern:"^[A-Za-z0-9]{1,8}$"`
		Value float64 `json:"value" minimum:"0"`
	}
	sizesOut struct{ Body []SizeDTO }
	// EstimatesDTO sets a project's estimate scheme.
	EstimatesDTO struct {
		Estimates string `json:"estimates" enum:"points,sizes,none"`
	}
)

func (t *Tracker) registerEstimateAPI(api *openapi.API) {
	huma.Register(api, op("trackerSizes", http.MethodGet, "/sizes", "The tenant's T-shirt sizes"),
		handle(t, func(ctx context.Context, _ *struct{}) (*sizesOut, error) {
			sizes, err := t.Sizes(ctx)
			out := &sizesOut{Body: []SizeDTO{}}
			for _, s := range sizes {
				out.Body = append(out.Body, SizeDTO(s))
			}
			return out, err
		}))

	huma.Register(api, noContent(op("trackerPutSize", http.MethodPut, "/sizes/{id}", "Add a size or change its value; its tasks follow (admins)")),
		handle(t, func(ctx context.Context, in *struct {
			ID   string `path:"id"`
			Body struct {
				Value float64 `json:"value" minimum:"0"`
			}
		},
		) (*struct{}, error) {
			return nil, t.PutSize(ctx, Size{ID: in.ID, Value: in.Body.Value})
		}))

	huma.Register(api, noContent(op("trackerDeleteSize", http.MethodDelete, "/sizes/{id}", "Delete an unused size (admins)")),
		handle(t, func(ctx context.Context, in *idIn) (*struct{}, error) {
			return nil, t.DeleteSize(ctx, in.ID)
		}))

	huma.Register(api, noContent(op("trackerSetProjectEstimates", http.MethodPut, "/projects/{ref}/estimates", "Set how a project's tasks are estimated (leads)")),
		handle(t, func(ctx context.Context, in *struct {
			Ref  string `path:"ref"`
			Body EstimatesDTO
		},
		) (*struct{}, error) {
			p, err := t.Project(ctx, in.Ref)
			if err != nil {
				return nil, err
			}
			return nil, t.SetProjectEstimates(ctx, p.ID, in.Body.Estimates)
		}))
}
