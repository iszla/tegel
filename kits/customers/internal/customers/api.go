package customers

import (
	"context"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/iszla/tegel/kits/customers/internal/workspace"
	"github.com/iszla/tegel/modules/openapi"
)

// The API's types. Every kit in a service shares one set of schema names,
// so these start with Customers.
type (
	// customersContactDTO is a person at a customer.
	customersContactDTO struct {
		ID    string `json:"id,omitempty"`
		Name  string `json:"name" maxLength:"200"`
		Title string `json:"title" maxLength:"200"`
		Email string `json:"email" maxLength:"200"`
		Phone string `json:"phone" maxLength:"200"`
	}
	// WriteDTO is what can be written about a customer. It and FilterParams
	// are exported because Huma leaves out embedded types that aren't; being
	// embedded, they are no schemas of their own.
	WriteDTO struct {
		Kind      string            `json:"kind" enum:"company,person"`
		Name      string            `json:"name"`
		Number    string            `json:"number" doc:"company number; Swedish ones are checked"`
		VATNumber string            `json:"vatNumber"`
		Email     string            `json:"email"`
		Phone     string            `json:"phone"`
		Website   string            `json:"website"`
		Address   string            `json:"address"`
		Postcode  string            `json:"postcode"`
		City      string            `json:"city"`
		Country   string            `json:"country" doc:"two letters; empty is SE"`
		Language  string            `json:"language" doc:"of what they are sent; empty: the company's"`
		Owner     string            `json:"owner" doc:"id of the member who looks after them"`
		Tags      []string          `json:"tags" nullable:"false"`
		Values    map[string]string `json:"values" doc:"the company's own fields, by field id"`
	}
	// customersNewDTO is a customer to add.
	customersNewDTO struct {
		WriteDTO
		Contacts []customersContactDTO `json:"contacts,omitempty" maxItems:"50"`
	}
	// customersChangeDTO is a change to a customer.
	customersChangeDTO struct {
		WriteDTO
		Version int64 `json:"version" doc:"the version the change was made from"`
	}
	// customersCustomerDTO is a customer.
	customersCustomerDTO struct {
		WriteDTO
		ID       string                `json:"id"`
		Contacts []customersContactDTO `json:"contacts" nullable:"false" doc:"empty in lists"`
		Version  int64                 `json:"version"`
		Archived bool                  `json:"archived"`
		Created  time.Time             `json:"created"`
		Updated  time.Time             `json:"updated"`
	}
	// customersPageDTO is a page of customers.
	customersPageDTO struct {
		Customers []customersCustomerDTO `json:"customers" nullable:"false"`
		Total     int                    `json:"total"`
	}
	// customersLikeDTO is a customer that may be the same.
	customersLikeDTO struct {
		ID       string `json:"id"`
		Name     string `json:"name"`
		City     string `json:"city"`
		Archived bool   `json:"archived"`
	}
	// customersFieldDTO is one of the company's own fields.
	customersFieldDTO struct {
		ID      string   `json:"id" doc:"empty for a new one"`
		Name    string   `json:"name"`
		Kind    string   `json:"kind" enum:"text,number,date,choice"`
		Choices []string `json:"choices" nullable:"false"`
	}
	// customersIDDTO is the id of something new.
	customersIDDTO struct {
		ID string `json:"id"`
	}
	// customersArchivedDTO archives a customer or brings it back.
	customersArchivedDTO struct {
		Archived bool `json:"archived"`
	}
	// customersFileDTO is a CSV file to import.
	customersFileDTO struct {
		File string `json:"file" doc:"the CSV file's text"`
	}
	// customersColumnDTO is a column of the file.
	customersColumnDTO struct {
		Name    string `json:"name"`
		Example string `json:"example"`
		To      string `json:"to" doc:"where it looks like it goes; empty: nowhere"`
	}
	// customersColumnsDTO is what a file has.
	customersColumnsDTO struct {
		Columns []customersColumnDTO `json:"columns" nullable:"false"`
		Rows    int                  `json:"rows"`
		Places  []string             `json:"places" nullable:"false" doc:"where a column can go, besides field:<id>"`
	}
	// customersImportDTO is an import.
	customersImportDTO struct {
		File       string   `json:"file"`
		To         []string `json:"to" nullable:"false" doc:"where each column goes; empty skips it"`
		Duplicates bool     `json:"duplicates" doc:"also add customers that look like one there is"`
		Try        bool     `json:"try" doc:"only say what would happen"`
	}
	// customersRowDTO is about a row that was left out, or is a duplicate.
	customersRowDTO struct {
		Row     int    `json:"row"`
		Name    string `json:"name"`
		Problem string `json:"problem" doc:"empty for a duplicate"`
		Same    string `json:"same" doc:"the customer it looks like"`
	}
	// customersImportedDTO is an import's outcome.
	customersImportedDTO struct {
		Added      int               `json:"added"`
		Problems   int               `json:"problems"`
		Duplicates int               `json:"duplicates"`
		Rows       []customersRowDTO `json:"rows" nullable:"false" doc:"the first problems and duplicates"`
	}
)

type (
	body[T any] struct{ Body T }
	idIn        struct {
		ID string `path:"id"`
	}
	contactIn struct {
		ID      string `path:"id"`
		Contact string `path:"contact"`
	}
	aboutIn struct {
		ID      string `path:"id"`
		Contact string `query:"contact"`
	}
	withID[T any] struct {
		ID   string `path:"id"`
		Body T
	}
	contactWriteIn struct {
		ID      string `path:"id"`
		Contact string `path:"contact"`
		Body    customersContactDTO
	}
	// FilterParams choose customers, in an address.
	FilterParams struct {
		Q        string `query:"q" maxLength:"200"`
		Kind     string `query:"kind" enum:"company,person"`
		Tag      string `query:"tag"`
		Owner    string `query:"owner"`
		Archived bool   `query:"archived"`
		Sort     string `query:"sort" enum:"name,updated,created"`
	}
	listIn struct {
		FilterParams
		Offset int `query:"offset" minimum:"0"`
		Limit  int `query:"limit" minimum:"1" maximum:"200" default:"50"`
	}
	likeIn struct {
		Name   string `query:"name" maxLength:"200"`
		Number string `query:"number" maxLength:"50"`
		Email  string `query:"email" maxLength:"200"`
	}
)

func (f FilterParams) filter() Filter {
	return Filter{Q: f.Q, Kind: f.Kind, Tag: f.Tag, Owner: f.Owner, Archived: f.Archived, Sort: f.Sort}
}

func (d WriteDTO) customer() Customer {
	return Customer{
		Kind: d.Kind, Name: d.Name, Number: d.Number, VATNumber: d.VATNumber, Email: d.Email, Phone: d.Phone, Website: d.Website, Address: d.Address,
		Postcode: d.Postcode, City: d.City, Country: d.Country, Language: d.Language, Owner: d.Owner, Tags: d.Tags, Values: d.Values,
	}
}

func toDTO(x Customer) customersCustomerDTO {
	d := customersCustomerDTO{
		Kind: x.Kind, Name: x.Name, Number: x.Number, VATNumber: x.VATNumber, Email: x.Email, Phone: x.Phone, Website: x.Website, Address: x.Address,
		Postcode: x.Postcode, City: x.City, Country: x.Country, Language: x.Language, Owner: x.Owner, Tags: x.Tags, Values: x.Values,
		ID: x.ID, Version: x.Version, Archived: x.Archived, Created: x.Created, Updated: x.Updated, Contacts: make([]customersContactDTO, len(x.Contacts)),
	}
	for i, p := range x.Contacts {
		d.Contacts[i] = customersContactDTO(p)
	}
	return d
}

const maxFile = 4 << 20

func op(id, method, path, summary string) huma.Operation {
	return huma.Operation{OperationID: "customers" + id, Method: method, Path: "/api/customers" + path, Summary: summary, Tags: []string{"customers"}}
}

func noContent(o huma.Operation) huma.Operation {
	o.DefaultStatus = http.StatusNoContent
	return o
}

func big(o huma.Operation) huma.Operation {
	o.MaxBodyBytes = maxFile
	return o
}

func (c *Customers) registerAPI(api *openapi.API) {
	huma.Register(api, op("List", http.MethodGet, "", "Find customers"), workspace.Handle(c.ws, func(ctx context.Context, in *listIn) (*body[customersPageDTO], error) {
		f := in.filter()
		f.Offset, f.Limit = in.Offset, in.Limit
		list, total, err := c.List(ctx, f)
		out := customersPageDTO{Customers: make([]customersCustomerDTO, len(list)), Total: total}
		for i, x := range list {
			out.Customers[i] = toDTO(x)
		}
		return &body[customersPageDTO]{out}, err
	}))
	huma.Register(api, op("Create", http.MethodPost, "", "Add a customer"), workspace.Handle(c.ws, func(ctx context.Context, in *body[customersNewDTO]) (*body[customersIDDTO], error) {
		x := in.Body.customer()
		for _, p := range in.Body.Contacts {
			x.Contacts = append(x.Contacts, Contact(p))
		}
		id, err := c.Create(ctx, x)
		return &body[customersIDDTO]{customersIDDTO{id}}, err
	}))
	huma.Register(api, op("Like", http.MethodGet, "/like", "Find customers that may be the same as a new one"), workspace.Handle(c.ws, func(ctx context.Context, in *likeIn) (*body[[]customersLikeDTO], error) {
		list, err := c.Like(ctx, Customer{Name: in.Name, Number: in.Number, Email: in.Email})
		out := make([]customersLikeDTO, len(list))
		for i, x := range list {
			out[i] = customersLikeDTO{ID: x.ID, Name: x.Name, City: x.City, Archived: x.Archived}
		}
		return &body[[]customersLikeDTO]{out}, err
	}))
	huma.Register(api, op("Tags", http.MethodGet, "/tags", "The tags in use, the most used first"), workspace.Handle(c.ws, func(ctx context.Context, _ *struct{}) (*body[[]string], error) {
		tags, err := c.Tags(ctx)
		return &body[[]string]{tags}, err
	}))
	huma.Register(api, op("Get", http.MethodGet, "/{id}", "A customer"), workspace.Handle(c.ws, func(ctx context.Context, in *idIn) (*body[customersCustomerDTO], error) {
		x, err := c.Get(ctx, in.ID)
		return &body[customersCustomerDTO]{toDTO(x)}, err
	}))
	huma.Register(api, noContent(op("Update", http.MethodPut, "/{id}", "Change a customer")), workspace.Handle(c.ws, func(ctx context.Context, in *withID[customersChangeDTO]) (*struct{}, error) {
		x := in.Body.customer()
		x.ID, x.Version = in.ID, in.Body.Version
		return nil, c.Update(ctx, x)
	}))
	huma.Register(api, noContent(op("Archive", http.MethodPut, "/{id}/archived", "Archive a customer or bring it back")), workspace.Handle(c.ws, func(ctx context.Context, in *withID[customersArchivedDTO]) (*struct{}, error) {
		return nil, c.Archive(ctx, in.ID, in.Body.Archived)
	}))
	huma.Register(api, op("AddContact", http.MethodPost, "/{id}/contacts", "Add a person at a customer"), workspace.Handle(c.ws, func(ctx context.Context, in *withID[customersContactDTO]) (*body[customersIDDTO], error) {
		in.Body.ID = ""
		id, err := c.SetContact(ctx, in.ID, Contact(in.Body))
		return &body[customersIDDTO]{customersIDDTO{id}}, err
	}))
	huma.Register(api, noContent(op("UpdateContact", http.MethodPut, "/{id}/contacts/{contact}", "Change a person at a customer")), workspace.Handle(c.ws, func(ctx context.Context, in *contactWriteIn) (*struct{}, error) {
		in.Body.ID = in.Contact
		_, err := c.SetContact(ctx, in.ID, Contact(in.Body))
		return nil, err
	}))
	c.registerData(api)
}

// registerData registers fields, files and what the GDPR asks for.
func (c *Customers) registerData(api *openapi.API) {
	huma.Register(api, op("Fields", http.MethodGet, "/fields", "The company's own fields"), workspace.Handle(c.ws, func(ctx context.Context, _ *struct{}) (*body[[]customersFieldDTO], error) {
		fields, err := c.Fields(ctx)
		out := make([]customersFieldDTO, len(fields))
		for i, f := range fields {
			out[i] = customersFieldDTO(f)
		}
		return &body[[]customersFieldDTO]{out}, err
	}))
	huma.Register(api, noContent(op("SetFields", http.MethodPut, "/fields", "Replace the company's own fields (admins)")), workspace.Handle(c.ws, func(ctx context.Context, in *body[[]customersFieldDTO]) (*struct{}, error) {
		fields := make([]Field, len(in.Body))
		for i, f := range in.Body {
			fields[i] = Field(f)
		}
		return nil, c.SetFields(ctx, fields)
	}))
	huma.Register(api, big(op("ReadColumns", http.MethodPost, "/import/columns", "What a CSV file has")), workspace.Handle(c.ws, func(ctx context.Context, in *body[customersFileDTO]) (*body[customersColumnsDTO], error) {
		columns, rows, err := c.ReadColumns(ctx, in.Body.File)
		out := customersColumnsDTO{Rows: rows, Places: places(), Columns: make([]customersColumnDTO, len(columns))}
		for i, col := range columns {
			out.Columns[i] = customersColumnDTO(col)
		}
		return &body[customersColumnsDTO]{out}, err
	}))
	huma.Register(api, big(op("Import", http.MethodPost, "/import", "Add customers from a CSV file")), workspace.Handle(c.ws, func(ctx context.Context, in *body[customersImportDTO]) (*body[customersImportedDTO], error) {
		res, err := c.Import(ctx, Import(in.Body))
		out := customersImportedDTO{Added: res.Added, Problems: res.Problems, Duplicates: res.Doubles, Rows: make([]customersRowDTO, len(res.Rows))}
		for i, r := range res.Rows {
			out.Rows[i] = customersRowDTO(r)
		}
		return &body[customersImportedDTO]{out}, err
	}))
	huma.Register(api, op("Export", http.MethodGet, "/export", "Customers as CSV"), workspace.Handle(c.ws, func(ctx context.Context, in *FilterParams) (*huma.StreamResponse, error) {
		if err := c.ws.Can(ctx, PermView); err != nil {
			return nil, err
		}
		return &huma.StreamResponse{Body: func(h huma.Context) {
			h.SetHeader("Content-Type", "text/csv; charset=utf-8")
			h.SetHeader("Content-Disposition", `attachment; filename="customers.csv"`)
			if err := c.Export(ctx, h.BodyWriter(), in.filter()); err != nil {
				c.log.ErrorContext(ctx, "export stopped", "err", err)
				panic(http.ErrAbortHandler) // the reader must see that the file is cut off
			}
		}}, nil
	}))
	huma.Register(api, op("About", http.MethodGet, "/{id}/about", "Everything held about a customer or one contact (owners)"), workspace.Handle(c.ws, func(ctx context.Context, in *aboutIn) (*body[map[string]any], error) {
		out, err := c.About(ctx, in.ID, in.Contact)
		return &body[map[string]any]{out}, err
	}))
	huma.Register(api, noContent(op("Erase", http.MethodDelete, "/{id}", "Erase a customer and everything about it (owners)")), workspace.Handle(c.ws, func(ctx context.Context, in *idIn) (*struct{}, error) {
		return nil, c.Erase(ctx, in.ID, "")
	}))
	huma.Register(api, noContent(op("EraseContact", http.MethodDelete, "/{id}/contacts/{contact}", "Remove a person at a customer, and everything about them")), workspace.Handle(c.ws, func(ctx context.Context, in *contactIn) (*struct{}, error) {
		return nil, c.Erase(ctx, in.ID, in.Contact)
	}))
}
