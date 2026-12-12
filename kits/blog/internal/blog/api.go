package blog

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/iszla/tegel/core/problem"
	"github.com/iszla/tegel/modules/files"
	"github.com/iszla/tegel/modules/images"
	"github.com/iszla/tegel/modules/openapi"
	"github.com/iszla/tegel/modules/tenant"
)

// DTOs of the editor API. They are the API's contract, separate from Post.
type (
	// PostDTO is a post as the editor sees it.
	PostDTO struct {
		ID         string         `json:"id"`
		Slug       string         `json:"slug"`
		Title      string         `json:"title"`
		Summary    string         `json:"summary"`
		Body       map[string]any `json:"body"`
		Tags       []string       `json:"tags"`
		AuthorID   string         `json:"authorId"`
		AuthorName string         `json:"authorName,omitempty"`
		State      string         `json:"state" enum:"draft,scheduled,published,unpublished"`
		PublishAt  *time.Time     `json:"publishAt,omitempty"`
		UpdatedAt  time.Time      `json:"updatedAt"`
		URL        string         `json:"url" doc:"public URL (live once published)"`
	}
	// DraftDTO is what the editor saves.
	DraftDTO struct {
		Title   string         `json:"title" minLength:"1" maxLength:"200"`
		Summary string         `json:"summary,omitempty" maxLength:"500"`
		Slug    string         `json:"slug,omitempty" maxLength:"80" doc:"empty: from the title (new posts) or unchanged"`
		Body    map[string]any `json:"body" doc:"TipTap document"`
		Tags    []string       `json:"tags,omitempty" maxItems:"10"`
	}
	// ImageDTO is an uploaded image.
	ImageDTO struct {
		ID     string `json:"id"`
		URL    string `json:"url" doc:"for <img src>: about 1280 pixels wide"`
		Width  int    `json:"width"`
		Height int    `json:"height"`
	}
	// WriterDTO is the signed-in writer.
	WriterDTO struct {
		ID   string `json:"id"`
		Name string `json:"name"`
		Role string `json:"role" enum:"writer,editor"`
	}

	// EditorSignInDTO is how writers sign in. (Every kit in a service shares
	// one set of schema names, so kits must not use the same.)
	EditorSignInDTO struct {
		URL string `json:"url" doc:"where to go to sign in, with return_to; empty: post username and password to /auth/login"`
	}

	postOut   struct{ Body PostDTO }
	postsOut  struct{ Body []PostDTO }
	imagesOut struct{ Body []ImageDTO }
	meOut     struct{ Body WriterDTO }
	signInOut struct{ Body EditorSignInDTO }
	idIn      struct {
		ID string `path:"id"`
	}
	draftIn  struct{ Body DraftDTO }
	updateIn struct {
		ID   string `path:"id"`
		Body DraftDTO
	}
	publishIn struct {
		ID   string `path:"id"`
		Body struct {
			At *time.Time `json:"at,omitempty" doc:"later: scheduled; empty or past: now"`
		}
	}
	previewOut struct {
		Body struct {
			URL string `json:"url" doc:"works for 24 hours, for anyone with the link"`
		}
	}
)

func (b *Blog) postDTO(ctx context.Context, p Post, names map[string]Author) PostDTO {
	var body map[string]any
	_ = json.Unmarshal(p.Body, &body)
	d := PostDTO{
		ID: p.ID, Slug: p.Slug, Title: p.Title, Summary: p.Summary, Body: body, Tags: p.Tags,
		AuthorID: p.AuthorID, AuthorName: names[p.AuthorID].Name, State: p.State(b.now()), UpdatedAt: p.UpdatedAt,
		URL: tenant.Prefix(ctx) + b.cfg.Prefix + "/" + p.Slug,
	}
	if d.Tags == nil {
		d.Tags = []string{}
	}
	if !p.PublishAt.IsZero() {
		at := p.PublishAt
		d.PublishAt = &at
	}
	return d
}

func (b *Blog) imageDTO(ctx context.Context, i Image) ImageDTO {
	return ImageDTO{ID: i.ID, URL: i.URL(tenant.Prefix(ctx) + b.cfg.Prefix), Width: i.Width, Height: i.Height}
}

func (d DraftDTO) draft() (Draft, error) {
	body, err := json.Marshal(d.Body)
	return Draft{Title: d.Title, Summary: d.Summary, Slug: d.Slug, Body: body, Tags: d.Tags}, err
}

// who is the signed-in writer, or the error to answer.
func (b *Blog) who(ctx context.Context, need Role) (Author, Role, error) {
	if _, ok := tenant.Lookup(ctx); !ok {
		return Author{}, NoRole, huma.Error404NotFound("")
	}
	a, role, ok := b.authors.Current(ctx)
	if !ok {
		return Author{}, NoRole, huma.Error401Unauthorized("sign in to write")
	}
	switch {
	case role == NoRole:
		return Author{}, NoRole, huma.Error403Forbidden("you need the blog-writer or blog-editor role to write here")
	case role < need:
		return Author{}, NoRole, huma.Error403Forbidden("only editors may do this")
	}
	return a, role, nil
}

// mayEdit checks that the caller may change the post: editors any, writers
// their own posts that aren't live.
func (b *Blog) mayEdit(ctx context.Context, id string) error {
	allow, err := b.editCheck(ctx)
	if err != nil {
		return err
	}
	p, err := b.posts.Get(ctx, id)
	if err != nil {
		return apiErr(err)
	}
	return allow(p)
}

// editCheck returns the caller's check for changing a post, for Update to
// run against the post as it is when it writes.
func (b *Blog) editCheck(ctx context.Context) (func(Post) error, error) {
	a, role, err := b.who(ctx, Writer)
	if err != nil {
		return nil, err
	}
	return func(p Post) error {
		if role < Editor && (p.AuthorID != a.ID || p.Status == StatusPublished) {
			return huma.Error403Forbidden("writers change their own posts until an editor publishes them")
		}
		return nil
	}, nil
}

func apiErr(err error) error {
	switch {
	case errors.Is(err, ErrNotFound):
		return huma.Error404NotFound("no such post")
	case errors.Is(err, ErrInvalid):
		return huma.Error422UnprocessableEntity(err.Error())
	}
	return err
}

func (b *Blog) one(ctx context.Context, p Post, err error) (*postOut, error) {
	if err != nil {
		return nil, apiErr(err)
	}
	return &postOut{Body: b.postDTO(ctx, p, b.namesOf(ctx, []Post{p}))}, nil
}

func (b *Blog) namesOf(ctx context.Context, posts []Post) map[string]Author {
	ids := make([]string, len(posts))
	for i, p := range posts {
		ids[i] = p.AuthorID
	}
	names, _ := b.authors.Get(ctx, ids)
	return names
}

func (b *Blog) registerAPI(api *openapi.API) {
	tags := []string{"blog"}
	op := func(id, method, path, summary string) huma.Operation {
		return huma.Operation{OperationID: id, Method: method, Path: "/api/blog" + path, Summary: summary, Tags: tags}
	}

	huma.Register(api, op("blogSignIn", http.MethodGet, "/signin", "How to sign in (public)"), func(context.Context, *struct{}) (*signInOut, error) {
		return &signInOut{Body: EditorSignInDTO{URL: b.signInURL}}, nil
	})

	huma.Register(api, op("blogMe", http.MethodGet, "/me", "The signed-in writer"), func(ctx context.Context, _ *struct{}) (*meOut, error) {
		a, role, err := b.who(ctx, Writer)
		if err != nil {
			return nil, err
		}
		r := "writer"
		if role == Editor {
			r = "editor"
		}
		return &meOut{Body: WriterDTO{ID: a.ID, Name: a.Name, Role: r}}, nil
	})

	huma.Register(api, op("blogListPosts", http.MethodGet, "/posts", "Posts, any state (writers: their own)"), func(ctx context.Context, _ *struct{}) (*postsOut, error) {
		a, role, err := b.who(ctx, Writer)
		if err != nil {
			return nil, err
		}
		q := ListQuery{}
		if role < Editor {
			q.AuthorID = a.ID
		}
		posts, err := b.posts.List(ctx, q)
		if err != nil {
			return nil, err
		}
		names := b.namesOf(ctx, posts)
		out := make([]PostDTO, len(posts))
		for i, p := range posts {
			out[i] = b.postDTO(ctx, p, names)
		}
		return &postsOut{Body: out}, nil
	})

	huma.Register(api, op("blogCreatePost", http.MethodPost, "/posts", "Create a draft"), func(ctx context.Context, in *draftIn) (*postOut, error) {
		a, _, err := b.who(ctx, Writer)
		if err != nil {
			return nil, err
		}
		d, err := in.Body.draft()
		if err != nil {
			return nil, huma.Error422UnprocessableEntity("body", err)
		}
		p, err := b.posts.Create(ctx, a.ID, d)
		return b.one(ctx, p, err)
	})

	huma.Register(api, op("blogGetPost", http.MethodGet, "/posts/{id}", "A post"), func(ctx context.Context, in *idIn) (*postOut, error) {
		a, role, err := b.who(ctx, Writer)
		if err != nil {
			return nil, err
		}
		p, err := b.posts.Get(ctx, in.ID)
		if err == nil && role < Editor && p.AuthorID != a.ID {
			err = ErrNotFound
		}
		return b.one(ctx, p, err)
	})

	huma.Register(api, op("blogUpdatePost", http.MethodPut, "/posts/{id}", "Save a post"), func(ctx context.Context, in *updateIn) (*postOut, error) {
		allow, err := b.editCheck(ctx)
		if err != nil {
			return nil, err
		}
		d, err := in.Body.draft()
		if err != nil {
			return nil, huma.Error422UnprocessableEntity("body", err)
		}
		p, err := b.posts.Update(ctx, in.ID, d, allow)
		return b.one(ctx, p, err)
	})

	huma.Register(api, op("blogPublishPost", http.MethodPost, "/posts/{id}/publish", "Publish now or later (editors)"), func(ctx context.Context, in *publishIn) (*postOut, error) {
		if _, _, err := b.who(ctx, Editor); err != nil {
			return nil, err
		}
		var at time.Time
		if in.Body.At != nil {
			at = *in.Body.At
		}
		p, err := b.posts.Publish(ctx, in.ID, at)
		return b.one(ctx, p, err)
	})

	huma.Register(api, op("blogUnpublishPost", http.MethodPost, "/posts/{id}/unpublish", "Take a post off the blog (editors)"), func(ctx context.Context, in *idIn) (*postOut, error) {
		if _, _, err := b.who(ctx, Editor); err != nil {
			return nil, err
		}
		p, err := b.posts.Unpublish(ctx, in.ID)
		return b.one(ctx, p, err)
	})

	huma.Register(api, huma.Operation{
		OperationID: "blogDeletePost", Method: http.MethodDelete, Path: "/api/blog/posts/{id}", Summary: "Delete a post", Tags: tags, DefaultStatus: http.StatusNoContent,
	}, func(ctx context.Context, in *idIn) (*struct{}, error) {
		if err := b.mayEdit(ctx, in.ID); err != nil {
			return nil, err
		}
		return nil, apiErr(b.posts.Delete(ctx, in.ID))
	})

	huma.Register(api, op("blogPreviewPost", http.MethodPost, "/posts/{id}/preview", "A preview link"), func(ctx context.Context, in *idIn) (*previewOut, error) {
		a, role, err := b.who(ctx, Writer)
		if err != nil {
			return nil, err
		}
		p, err := b.posts.Get(ctx, in.ID)
		if err != nil || (role < Editor && p.AuthorID != a.ID) {
			return nil, huma.Error404NotFound("no such post")
		}
		out := &previewOut{}
		out.Body.URL = tenant.Prefix(ctx) + b.cfg.Prefix + "/preview/" + p.ID + "?t=" + b.previews.token(ctx, p.ID)
		return out, nil
	})

	huma.Register(api, op("blogListImages", http.MethodGet, "/images", "Uploaded images"), func(ctx context.Context, _ *struct{}) (*imagesOut, error) {
		if _, _, err := b.who(ctx, Writer); err != nil {
			return nil, err
		}
		list, err := b.images.List(ctx)
		if err != nil {
			return nil, err
		}
		out := make([]ImageDTO, len(list))
		for i, img := range list {
			out[i] = b.imageDTO(ctx, img)
		}
		return &imagesOut{Body: out}, nil
	})
}

// upload is POST /api/blog/images (multipart, field "file"). It is a raw
// route: Huma would buffer the whole body.
func (b *Blog) upload(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	a, _, err := b.who(ctx, Writer)
	if err != nil {
		status := http.StatusInternalServerError
		if se, ok := errors.AsType[huma.StatusError](err); ok {
			status = se.GetStatus()
		}
		problem.Write(w, r, problem.New(status, ""))
		return
	}
	ups, _, err := files.Receive(w, r, files.UploadOptions{MaxBytes: 25 << 20, MaxFiles: 1, Accept: []string{"image/jpeg", "image/png"}})
	if err != nil {
		files.WriteError(w, r, err)
		return
	}
	defer func() { _ = ups[0].Remove() }()
	f, err := os.Open(ups[0].Path) //nolint:gosec // the temp file files.Receive made, not a client path
	if err != nil {
		b.fail(w, r, err)
		return
	}
	defer func() { _ = f.Close() }()
	img, err := b.images.Upload(ctx, a.ID, f)
	switch {
	case errors.Is(err, images.ErrTooLarge):
		problem.Write(w, r, problem.New(http.StatusRequestEntityTooLarge, err.Error()))
		return
	case errors.Is(err, images.ErrUnsupported), errors.Is(err, images.ErrInvalid):
		problem.Write(w, r, problem.New(http.StatusUnsupportedMediaType, err.Error()))
		return
	case err != nil:
		b.fail(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(b.imageDTO(ctx, img))
}
