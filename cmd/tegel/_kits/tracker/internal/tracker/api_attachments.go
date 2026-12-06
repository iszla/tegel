package tracker

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/go-chi/chi/v5"

	"github.com/iszla/tegel/core/problem"
	"github.com/iszla/tegel/modules/auth"
	"github.com/iszla/tegel/modules/files"
	"github.com/iszla/tegel/modules/openapi"
	"github.com/iszla/tegel/modules/tenant"
)

type (
	// AttachmentDTO is a file on a task; download it from url.
	AttachmentDTO struct {
		ID          string    `json:"id"`
		TaskID      string    `json:"taskId"`
		Name        string    `json:"name"`
		ContentType string    `json:"contentType"`
		Size        int64     `json:"size"`
		Author      string    `json:"author"`
		Created     time.Time `json:"created"`
		URL         string    `json:"url"`
	}
	attachmentsOut struct{ Body []AttachmentDTO }
)

func attachmentDTO(ctx context.Context, a Attachment) AttachmentDTO {
	return AttachmentDTO{
		ID: a.ID, TaskID: a.TaskID, Name: a.Name, ContentType: a.ContentType, Size: a.Size, Author: a.Author, Created: a.Created,
		URL: tenant.Prefix(ctx) + "/api/tracker/attachments/" + a.ID,
	}
}

func (t *Tracker) registerAttachmentAPI(api *openapi.API) {
	if t.files == nil {
		return
	}
	huma.Register(api, op("trackerAttachments", http.MethodGet, "/tasks/{ref}/attachments", "A task's files (upload with a multipart POST to the same path)"),
		handle(t, func(ctx context.Context, in *refIn) (*attachmentsOut, error) {
			list, err := t.Attachments(ctx, in.Ref)
			out := &attachmentsOut{Body: []AttachmentDTO{}}
			for _, a := range list {
				out.Body = append(out.Body, attachmentDTO(ctx, a))
			}
			return out, err
		}))
	huma.Register(api, noContent(op("trackerDeleteAttachment", http.MethodDelete, "/attachments/{id}", "Delete your file (leads: any file)")),
		handle(t, func(ctx context.Context, in *idIn) (*struct{}, error) {
			return nil, t.DeleteAttachment(ctx, in.ID)
		}))
}

// uploadRoute and the download are plain routes: Huma would buffer the
// body, and downloads need Range and conditional requests.
func (t *Tracker) uploadRoute(r chi.Router) {
	r.Post("/api/tracker/tasks/{ref}/attachments", func(w http.ResponseWriter, r *http.Request) {
		if !t.rawSignedIn(w, r) {
			return
		}
		// MaxBytes is the whole body: room for every file at the limit;
		// the loop below holds each file to it.
		ups, _, err := files.Receive(w, r, files.UploadOptions{MaxBytes: maxUploadFiles*MaxAttachmentBytes + 1<<20, MaxFiles: maxUploadFiles})
		if err != nil {
			files.WriteError(w, r, err)
			return
		}
		defer func() {
			for _, u := range ups {
				_ = u.Remove()
			}
		}()
		for _, u := range ups {
			if u.Size > MaxAttachmentBytes {
				problem.Write(w, r, problem.New(http.StatusRequestEntityTooLarge, "a file is over 25 MiB"))
				return
			}
		}
		out := []AttachmentDTO{}
		for _, u := range ups {
			f, err := os.Open(u.Path)
			if err != nil {
				rawError(w, r, err)
				return
			}
			a, err := t.Attach(r.Context(), chi.URLParam(r, "ref"), u.Filename, u.ContentType, f)
			_ = f.Close()
			if err != nil {
				rawError(w, r, err)
				return
			}
			out = append(out, attachmentDTO(r.Context(), a))
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(out)
	})
	r.Get("/api/tracker/attachments/{id}", func(w http.ResponseWriter, r *http.Request) {
		if !t.rawSignedIn(w, r) {
			return
		}
		a, f, err := t.OpenAttachment(r.Context(), chi.URLParam(r, "id"))
		if err != nil {
			rawError(w, r, err)
			return
		}
		defer func() { _ = f.Close() }()
		// Only raster images show inline; everything else (HTML and SVG
		// included) downloads, so a file can't run script on this origin.
		inline := strings.HasPrefix(a.ContentType, "image/") && a.ContentType != "image/svg+xml"
		ct := a.ContentType
		if !inline {
			ct = "application/octet-stream"
		}
		files.ServeContent(w, r, f, a.Created, files.Options{Name: a.Name, Inline: inline, ContentType: ct, CacheControl: "private, no-cache"})
	})
}

func (t *Tracker) rawSignedIn(w http.ResponseWriter, r *http.Request) bool {
	if _, ok := tenant.Lookup(r.Context()); !ok {
		problem.Write(w, r, problem.New(http.StatusNotFound, ""))
		return false
	}
	p, ok := auth.From(r.Context())
	if !ok {
		problem.Write(w, r, problem.New(http.StatusUnauthorized, "sign in"))
		return false
	}
	member, err := t.member(r.Context(), p)
	if err != nil {
		rawError(w, r, err)
		return false
	}
	if !member {
		problem.Write(w, r, problem.New(http.StatusForbidden, errNotMember))
		return false
	}
	return true
}

func rawError(w http.ResponseWriter, r *http.Request, err error) {
	if se, ok := errors.AsType[huma.StatusError](apiError(err)); ok {
		problem.Write(w, r, problem.New(se.GetStatus(), se.Error()))
		return
	}
	problem.Write(w, r, problem.New(http.StatusInternalServerError, ""))
}
