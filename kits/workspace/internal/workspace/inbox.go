package workspace

import (
	"context"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/iszla/tegel/modules/inbox"
	"github.com/iszla/tegel/modules/openapi"
)

type (
	// workspaceNoticeDTO is a notification.
	workspaceNoticeDTO struct {
		ID     string    `json:"id"`
		Kind   string    `json:"kind"`
		Title  string    `json:"title" doc:"empty when what it is about is gone"`
		Text   string    `json:"text"`
		Path   string    `json:"path" doc:"its page inside the workspace"`
		Actor  string    `json:"actor" doc:"name of who caused it"`
		Count  int       `json:"count" doc:"how many it stands for"`
		At     time.Time `json:"at"`
		Unread bool      `json:"unread"`
	}
	// workspaceInboxDTO is the newest notifications.
	workspaceInboxDTO struct {
		Notices []workspaceNoticeDTO `json:"notices" nullable:"false"`
		Unread  int                  `json:"unread"`
		Next    string               `json:"next" doc:"empty on the last page"`
	}
	// workspaceUnreadDTO is how many notifications are unread.
	workspaceUnreadDTO struct {
		Unread int `json:"unread"`
	}
	// workspaceNoticeKindDTO is a kind of notification, and whether the
	// caller gets it.
	workspaceNoticeKindDTO struct {
		ID   string `json:"id"`
		Name string `json:"name" doc:"in English; the screens have their own"`
		On   bool   `json:"on"`
	}
	noticeKindIn struct {
		ID   string `path:"id"`
		Body struct {
			On bool `json:"on"`
		}
	}
	inboxIn struct {
		After string `query:"after"`
	}
)

// registerInbox serves the caller's notifications. Kits send them through
// the inbox module; an item's Link is a page inside the workspace.
func (w *Workspace) registerInbox(api *openapi.API) {
	if w.Inbox == nil {
		return
	}
	huma.Register(api, op("Inbox", http.MethodGet, "/inbox", "Your notifications, newest first"), Handle(w, func(ctx context.Context, in *inboxIn) (*body[workspaceInboxDTO], error) {
		page, err := w.Inbox.List(ctx, inbox.ListOptions{After: in.After, Limit: 30})
		if err != nil {
			return nil, err
		}
		actors := []string{}
		for _, e := range page.Entries {
			if e.Actor != "" {
				actors = append(actors, e.Actor)
			}
		}
		people, err := w.People.People(ctx, actors)
		out := workspaceInboxDTO{Notices: make([]workspaceNoticeDTO, len(page.Entries)), Unread: page.Unread, Next: page.Next}
		for i, e := range page.Entries {
			out.Notices[i] = workspaceNoticeDTO{ID: e.ID, Kind: e.Kind, Title: e.Item.Title, Text: e.Item.Text, Path: e.Item.Link, Actor: people[e.Actor].Name, Count: e.Count, At: e.Updated, Unread: !e.Read}
		}
		return &body[workspaceInboxDTO]{out}, err
	}))
	huma.Register(api, op("Unread", http.MethodGet, "/inbox/unread", "How many of your notifications are unread"), Handle(w, func(ctx context.Context, _ *struct{}) (*body[workspaceUnreadDTO], error) {
		n, err := w.Inbox.Unread(ctx)
		return &body[workspaceUnreadDTO]{workspaceUnreadDTO{n}}, err
	}))
	huma.Register(api, noContent(op("Read", http.MethodPost, "/inbox/{id}/read", "Mark a notification read")), Handle(w, func(ctx context.Context, in *userIn) (*struct{}, error) {
		return nil, w.Inbox.MarkRead(ctx, in.ID)
	}))
	huma.Register(api, noContent(op("ReadAll", http.MethodPost, "/inbox/read", "Mark all your notifications read")), Handle(w, func(ctx context.Context, _ *struct{}) (*struct{}, error) {
		return nil, w.Inbox.MarkAllRead(ctx)
	}))
	huma.Register(api, op("NoticeKinds", http.MethodGet, "/inbox/kinds", "The kinds of notifications and which you get"), Handle(w, func(ctx context.Context, _ *struct{}) (*body[[]workspaceNoticeKindDTO], error) {
		prefs, err := w.Inbox.Prefs(ctx)
		out := make([]workspaceNoticeKindDTO, len(prefs))
		for i, p := range prefs {
			out[i] = workspaceNoticeKindDTO(p)
		}
		return &body[[]workspaceNoticeKindDTO]{out}, err
	}))
	huma.Register(api, noContent(op("SetNoticeKind", http.MethodPut, "/inbox/kinds/{id}", "Turn a kind of notification on or off")), Handle(w, func(ctx context.Context, in *noticeKindIn) (*struct{}, error) {
		return nil, w.Inbox.SetPref(ctx, in.ID, in.Body.On)
	}))
}
