package tracker

import (
	"context"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/iszla/tegel/modules/openapi"
)

type (
	// AppManifestDTO describes an app to install.
	AppManifestDTO struct {
		ID          string   `json:"id" doc:"lowercase letters, digits and -, 2 to 32 characters; the app's subject is app:<id>"`
		Name        string   `json:"name"`
		Description string   `json:"description,omitempty"`
		Homepage    string   `json:"homepage,omitempty"`
		Role        string   `json:"role" doc:"the role granted to the app, such as tracker-viewer or tracker-member"`
		Projects    []string `json:"projects,omitempty" doc:"project ids or keys the role is limited to; empty: the whole tenant"`
		WebhookURL  string   `json:"webhookUrl,omitempty"`
		Events      []string `json:"events,omitempty" doc:"task.created, task.updated, comment.created, or prefixes ending in *"`
	}
	// AppWebhookDTO is the delivery state of an app's webhook.
	AppWebhookDTO struct {
		Enabled        bool      `json:"enabled"`
		DisabledReason string    `json:"disabledReason,omitempty" doc:"manual or failing"`
		FailingSince   time.Time `json:"failingSince,omitzero"`
		LastSuccess    time.Time `json:"lastSuccess,omitzero"`
	}
	// AppDTO is an installed app.
	AppDTO struct {
		AppManifestDTO
		InstalledBy string         `json:"installedBy"`
		Installed   time.Time      `json:"installed"`
		Webhook     *AppWebhookDTO `json:"webhook,omitempty"`
	}
	// InstalledAppDTO is shown once, after installing.
	InstalledAppDTO struct {
		App    AppDTO `json:"app"`
		Token  string `json:"token" doc:"the app's API token; shown only now"`
		Secret string `json:"secret,omitempty" doc:"the webhook signing secret; shown only now"`
	}
	// RemoteLinkInDTO is a remote link to set.
	RemoteLinkInDTO struct {
		URL    string `json:"url" doc:"http(s); setting the same URL again replaces your link"`
		Title  string `json:"title" maxLength:"200"`
		Status string `json:"status,omitempty" maxLength:"60"`
		Tone   string `json:"tone,omitempty" enum:"neutral,good,warning,bad"`
	}
	// RemoteLinkDTO is a remote link on a task.
	RemoteLinkDTO struct {
		ID        string    `json:"id"`
		TaskID    string    `json:"taskId"`
		URL       string    `json:"url"`
		Title     string    `json:"title"`
		Status    string    `json:"status,omitempty"`
		Tone      string    `json:"tone,omitempty"`
		Owner     string    `json:"owner" doc:"app:<id> or user:<id>"`
		OwnerName string    `json:"ownerName,omitempty"`
		Updated   time.Time `json:"updated"`
	}
	// AttemptDTO is one try at delivering a webhook event.
	AttemptDTO struct {
		DeliveryID   string    `json:"deliveryId"`
		Event        string    `json:"event"`
		Attempt      int       `json:"attempt"`
		Status       string    `json:"status" doc:"succeeded, failed, dropped"`
		ResponseCode int       `json:"responseCode,omitempty"`
		LatencyMs    int64     `json:"latencyMs"`
		Error        string    `json:"error,omitempty"`
		At           time.Time `json:"at"`
	}
	appIDIn struct {
		ID string `path:"id"`
	}
	appsOut        struct{ Body []AppDTO }
	remoteLinksOut struct{ Body []RemoteLinkDTO }
	secretOut      struct {
		Body struct {
			Value string `json:"value" doc:"shown only now"`
		}
	}
)

func appDTO(a App) AppDTO {
	m := a.AppManifest
	out := AppDTO{
		AppManifestDTO: AppManifestDTO(m),
		InstalledBy:    a.InstalledBy, Installed: a.Installed,
	}
	if w := a.Webhook; w != nil {
		out.Webhook = &AppWebhookDTO{Enabled: w.Enabled, DisabledReason: w.DisabledReason, FailingSince: w.FailingSince, LastSuccess: w.LastSuccess}
	}
	return out
}

func remoteLinkDTO(l RemoteLink) RemoteLinkDTO {
	return RemoteLinkDTO(l)
}

func secret(v string, err error) (*secretOut, error) {
	out := &secretOut{}
	out.Body.Value = v
	return out, err
}

func (t *Tracker) registerAppAPI(api *openapi.API) {
	huma.Register(api, op("trackerApps", http.MethodGet, "/apps", "Installed apps (admins)"),
		handle(t, func(ctx context.Context, _ *struct{}) (*appsOut, error) {
			apps, err := t.Apps(ctx)
			out := &appsOut{Body: []AppDTO{}}
			for _, a := range apps {
				out.Body = append(out.Body, appDTO(a))
			}
			return out, err
		}))
	huma.Register(api, op("trackerAppEvents", http.MethodGet, "/apps/events", "Webhook events apps may subscribe to"),
		handle(t, func(context.Context, *struct{}) (*struct{ Body []string }, error) {
			return &struct{ Body []string }{Body: AppEvents()}, nil
		}))
	huma.Register(api, op("trackerInstallApp", http.MethodPost, "/apps", "Install an app (admins): returns its token and webhook secret, once"),
		handle(t, func(ctx context.Context, in *struct{ Body AppManifestDTO }) (*struct{ Body InstalledAppDTO }, error) {
			got, err := t.InstallApp(ctx, AppManifest(in.Body))
			return &struct{ Body InstalledAppDTO }{Body: InstalledAppDTO{App: appDTO(got.App), Token: got.Token, Secret: got.Secret}}, err
		}))
	huma.Register(api, noContent(op("trackerUninstallApp", http.MethodDelete, "/apps/{id}", "Uninstall an app: its token, grants, webhook and remote links go (admins)")),
		handle(t, func(ctx context.Context, in *appIDIn) (*struct{}, error) { return nil, t.UninstallApp(ctx, in.ID) }))
	huma.Register(api, op("trackerRotateAppToken", http.MethodPost, "/apps/{id}/token", "Replace an app's token (admins)"),
		handle(t, func(ctx context.Context, in *appIDIn) (*secretOut, error) {
			return secret(t.RotateAppToken(ctx, in.ID))
		}))
	huma.Register(api, op("trackerRotateAppSecret", http.MethodPost, "/apps/{id}/secret", "Replace an app's webhook secret (admins)"),
		handle(t, func(ctx context.Context, in *appIDIn) (*secretOut, error) {
			return secret(t.RotateAppSecret(ctx, in.ID))
		}))
	huma.Register(api, noContent(op("trackerEnableAppWebhook", http.MethodPost, "/apps/{id}/webhook/enable", "Turn an app's webhook back on (admins)")),
		handle(t, func(ctx context.Context, in *appIDIn) (*struct{}, error) { return nil, t.EnableAppWebhook(ctx, in.ID) }))

	huma.Register(api, op("trackerAppAttempts", http.MethodGet, "/apps/{id}/attempts", "The latest delivery attempts of an app's webhook (admins)"),
		handle(t, func(ctx context.Context, in *appIDIn) (*struct{ Body []AttemptDTO }, error) {
			list, err := t.AppAttempts(ctx, in.ID)
			out := &struct{ Body []AttemptDTO }{Body: []AttemptDTO{}}
			for _, a := range list {
				out.Body = append(out.Body, AttemptDTO{
					DeliveryID: a.DeliveryID, Event: a.Event, Attempt: a.Attempt, Status: a.Status, ResponseCode: a.ResponseCode,
					LatencyMs: a.Latency.Milliseconds(), Error: a.Error, At: a.At,
				})
			}
			return out, err
		}))
	huma.Register(api, noContent(op("trackerRedeliverApp", http.MethodPost, "/apps/{id}/deliveries/{delivery}/redeliver", "Send a delivery again (admins)")),
		handle(t, func(ctx context.Context, in *struct {
			ID       string `path:"id"`
			Delivery string `path:"delivery"`
		},
		) (*struct{}, error) {
			return nil, t.RedeliverApp(ctx, in.ID, in.Delivery)
		}))
	huma.Register(api, op("trackerRemoteLinks", http.MethodGet, "/tasks/{ref}/remote-links", "A task's remote links"),
		handle(t, func(ctx context.Context, in *struct {
			Ref string `path:"ref"`
		},
		) (*remoteLinksOut, error) {
			links, err := t.RemoteLinks(ctx, in.Ref)
			out := &remoteLinksOut{Body: []RemoteLinkDTO{}}
			for _, l := range links {
				out.Body = append(out.Body, remoteLinkDTO(l))
			}
			return out, err
		}))
	huma.Register(api, op("trackerSetRemoteLink", http.MethodPut, "/tasks/{ref}/remote-links", "Add or replace your remote link on a task"),
		handle(t, func(ctx context.Context, in *struct {
			Ref  string `path:"ref"`
			Body RemoteLinkInDTO
		},
		) (*struct{ Body RemoteLinkDTO }, error) {
			b := in.Body
			l, err := t.SetRemoteLink(ctx, in.Ref, RemoteLink{URL: b.URL, Title: b.Title, Status: b.Status, Tone: b.Tone})
			return &struct{ Body RemoteLinkDTO }{Body: remoteLinkDTO(l)}, err
		}))
	huma.Register(api, noContent(op("trackerDeleteRemoteLink", http.MethodDelete, "/remote-links/{id}", "Remove a remote link (its owner, or a lead)")),
		handle(t, func(ctx context.Context, in *struct {
			ID string `path:"id"`
		},
		) (*struct{}, error) {
			return nil, t.DeleteRemoteLink(ctx, in.ID)
		}))
}
