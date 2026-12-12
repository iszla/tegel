package customers

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/iszla/tegel/kits/customers/internal/workspace"
	"github.com/iszla/tegel/modules/mcp"
)

// wireTools gives people's AI assistants the customers (ADR-0028). The tools
// take and answer names where the API has ids.
func (c *Customers) wireTools() {
	c.ws.ExplainTools(`Tools that start with customers_ are the register of companies and people the business deals with. Every other part uses it: where a tool asks for a customer, give the id or the exact name. Look for a customer before you add one, so that nobody is there twice.`)
	workspace.AddTool(c.ws, mcp.Tool{Name: "customers_find", Title: "Find customers", Perm: PermView, Description: "Finds customers by words in the name, number, address, email, tags or contacts, and by kind, tag or who looks after them. Without anything it lists all, by name."}, c.toolFind)
	workspace.AddTool(c.ws, mcp.Tool{Name: "customers_get", Title: "Read a customer", Perm: PermView, Description: "Returns everything in the register about a customer, with contacts."}, c.toolGet)
	workspace.AddTool(c.ws, mcp.Tool{Name: "customers_create", Title: "Add a customer", Perm: PermEdit, Writes: true, Description: "Adds a company or a person. It is refused if one like it is there already, unless you say that it is another."}, c.toolCreate)
	workspace.AddTool(c.ws, mcp.Tool{Name: "customers_update", Title: "Change a customer", Perm: PermEdit, Writes: true, Description: "Changes the fields you give and leaves the others. An empty text clears a field."}, c.toolUpdate)
	workspace.AddTool(c.ws, mcp.Tool{Name: "customers_set_contact", Title: "Add or change a contact", Perm: PermEdit, Writes: true, Description: "Adds a person at a customer, or with a contact's id changes the fields you give."}, c.toolContact)
	workspace.AddTool(c.ws, mcp.Tool{Name: "customers_archive", Title: "Archive a customer", Perm: PermEdit, Writes: true, Description: "Hides a customer from lists and searches, or brings them back. Nothing is deleted."}, c.toolArchive)
}

// Named finds the customer an assistant calls ref: an id, or a name only one
// has. For the tools of other kits.
func (c *Customers) Named(ctx context.Context, ref string) (Customer, error) {
	ref = strings.TrimSpace(ref)
	if strings.HasPrefix(ref, "cus_") {
		return c.Get(ctx, ref)
	}
	if ref == "" {
		return Customer{}, fmt.Errorf("%w: say which customer", workspace.ErrInvalid)
	}
	list, _, err := c.List(ctx, Filter{Q: ref, Limit: 20})
	if err != nil {
		return Customer{}, err
	}
	same := slices.DeleteFunc(slices.Clone(list), func(x Customer) bool { return !strings.EqualFold(x.Name, ref) })
	if len(same) == 1 {
		return c.Get(ctx, same[0].ID)
	}
	if len(same) == 0 {
		same = list
	}
	like := []string{}
	for _, x := range same {
		like = append(like, x.Name+" ("+x.ID+")")
	}
	if len(like) == 0 {
		return Customer{}, fmt.Errorf("%w: there is no customer called %q", workspace.ErrInvalid, ref)
	}
	return Customer{}, fmt.Errorf("%w: %q isn't one customer. Give the id of the right one: %s", workspace.ErrInvalid, ref, strings.Join(like, ", "))
}

type (
	toolFindIn struct {
		Text     string `json:"text,omitempty"`
		Kind     string `json:"kind,omitempty" enum:"company,person"`
		Tag      string `json:"tag,omitempty"`
		Owner    string `json:"owner,omitempty" jsonschema:"who looks after them: name or id of a member, or me"`
		Archived bool   `json:"archived,omitempty" jsonschema:"those that are archived, instead of the others"`
		Sort     string `json:"sort,omitempty" enum:"name,updated,created" jsonschema:"updated and created have the latest first"`
		Limit    int    `json:"limit,omitempty" jsonschema:"how many, at most 200. 50 if left out"`
		Offset   int    `json:"offset,omitempty"`
	}
	toolBriefDTO struct {
		ID     string   `json:"id"`
		Name   string   `json:"name"`
		Kind   string   `json:"kind"`
		Number string   `json:"number,omitempty"`
		Email  string   `json:"email,omitempty"`
		Phone  string   `json:"phone,omitempty"`
		City   string   `json:"city,omitempty"`
		Owner  string   `json:"owner,omitempty"`
		Tags   []string `json:"tags,omitempty"`
		URL    string   `json:"url"`
	}
	toolListDTO struct {
		Customers []toolBriefDTO `json:"customers"`
		Total     int            `json:"total" jsonschema:"how many there are in all"`
	}
	toolCustomerDTO struct {
		toolBriefDTO
		VATNumber string            `json:"vat_number,omitempty"`
		Website   string            `json:"website,omitempty"`
		Address   string            `json:"address,omitempty"`
		Postcode  string            `json:"postcode,omitempty"`
		Country   string            `json:"country,omitempty"`
		Language  string            `json:"language,omitempty"`
		Fields    map[string]string `json:"fields,omitempty"`
		Contacts  []toolContactDTO  `json:"contacts"`
		Archived  bool              `json:"archived,omitempty"`
	}
	toolContactDTO struct {
		ID    string `json:"id"`
		Name  string `json:"name"`
		Title string `json:"title,omitempty"`
		Email string `json:"email,omitempty"`
		Phone string `json:"phone,omitempty"`
	}
	toolRefIn struct {
		Customer string `json:"customer" jsonschema:"id or name"`
	}
)

func (c *Customers) brief(ctx context.Context, members []workspace.Member, x Customer) toolBriefDTO {
	return toolBriefDTO{ID: x.ID, Name: x.Name, Kind: x.Kind, Number: x.Number, Email: x.Email, Phone: x.Phone, City: x.City, Owner: workspace.MemberName(members, x.Owner), Tags: x.Tags, URL: c.ws.PageURL(ctx, "customers/"+x.ID)}
}

func (c *Customers) toolFind(ctx context.Context, in toolFindIn) (toolListDTO, error) {
	out := toolListDTO{Customers: []toolBriefDTO{}}
	members, err := c.ws.Members(ctx)
	if err != nil {
		return out, err
	}
	owner, err := workspace.PickMember(ctx, members, in.Owner)
	if err != nil {
		return out, err
	}
	if in.Limit <= 0 {
		in.Limit = 50
	}
	list, total, err := c.List(ctx, Filter{Q: in.Text, Kind: in.Kind, Tag: in.Tag, Owner: owner, Archived: in.Archived, Sort: in.Sort, Limit: min(in.Limit, 200), Offset: max(in.Offset, 0)})
	for _, x := range list {
		out.Customers = append(out.Customers, c.brief(ctx, members, x))
	}
	out.Total = total
	return out, err
}

func (c *Customers) toolGet(ctx context.Context, in toolRefIn) (toolCustomerDTO, error) {
	x, err := c.Named(ctx, in.Customer)
	if err != nil {
		return toolCustomerDTO{}, err
	}
	members, err := c.ws.Members(ctx)
	if err != nil {
		return toolCustomerDTO{}, err
	}
	fields, err := c.Fields(ctx)
	if err != nil {
		return toolCustomerDTO{}, err
	}
	out := toolCustomerDTO{
		toolBriefDTO: c.brief(ctx, members, x), VATNumber: x.VATNumber, Website: x.Website, Address: x.Address, Postcode: x.Postcode,
		Country: x.Country, Language: x.Language, Contacts: []toolContactDTO{}, Archived: x.Archived,
	}
	for _, f := range fields {
		if v := x.Values[f.ID]; v != "" {
			if out.Fields == nil {
				out.Fields = map[string]string{}
			}
			out.Fields[f.Name] = v
		}
	}
	for _, p := range x.Contacts {
		out.Contacts = append(out.Contacts, toolContactDTO(p))
	}
	return out, nil
}

// toolWriteIn is what can be changed, where what is left out stays.
type toolWriteIn struct {
	Number    *string           `json:"number,omitempty" jsonschema:"company number; Swedish ones are checked"`
	VATNumber *string           `json:"vat_number,omitempty"`
	Email     *string           `json:"email,omitempty"`
	Phone     *string           `json:"phone,omitempty"`
	Website   *string           `json:"website,omitempty"`
	Address   *string           `json:"address,omitempty"`
	Postcode  *string           `json:"postcode,omitempty"`
	City      *string           `json:"city,omitempty"`
	Country   *string           `json:"country,omitempty" jsonschema:"two letters, SE"`
	Language  *string           `json:"language,omitempty" jsonschema:"of what they are sent, such as sv or en. Empty is the company's"`
	Owner     *string           `json:"owner,omitempty" jsonschema:"who looks after them: name or id of a member, me, or nobody"`
	Tags      *[]string         `json:"tags,omitempty" jsonschema:"all tags, replacing those there are"`
	Fields    map[string]string `json:"fields,omitempty" jsonschema:"the company's own fields, by name"`
}

func (c *Customers) apply(ctx context.Context, x *Customer, in toolWriteIn) error {
	for to, from := range map[*string]*string{
		&x.Number: in.Number, &x.VATNumber: in.VATNumber, &x.Email: in.Email, &x.Phone: in.Phone, &x.Website: in.Website, &x.Address: in.Address,
		&x.Postcode: in.Postcode, &x.City: in.City, &x.Country: in.Country, &x.Language: in.Language,
	} {
		if from != nil {
			*to = *from
		}
	}
	if in.Owner != nil {
		members, err := c.ws.Members(ctx)
		if err != nil {
			return err
		}
		if x.Owner, err = workspace.PickMember(ctx, members, *in.Owner); err != nil {
			return err
		}
	}
	if in.Tags != nil {
		x.Tags = *in.Tags
	}
	if len(in.Fields) == 0 {
		return nil
	}
	fields, err := c.Fields(ctx)
	if err != nil {
		return err
	}
	values := map[string]string{}
	maps.Copy(values, x.Values)
	for name, v := range in.Fields {
		f, err := workspace.Pick("field", name, fields, func(f Field) []string { return []string{f.ID, f.Name} })
		if err != nil {
			return err
		}
		values[f.ID] = v
	}
	x.Values = values
	return nil
}

func (c *Customers) toolCreate(ctx context.Context, in struct {
	Kind string `json:"kind" enum:"company,person"`
	Name string `json:"name"`
	toolWriteIn
	Contacts []struct {
		Name  string `json:"name"`
		Title string `json:"title,omitempty"`
		Email string `json:"email,omitempty"`
		Phone string `json:"phone,omitempty"`
	} `json:"contacts,omitempty" jsonschema:"people there"`
	Another bool `json:"another,omitempty" jsonschema:"add it although there is one like it. Ask the person first"`
},
) (toolCustomerDTO, error) {
	x := Customer{Kind: in.Kind, Name: in.Name}
	if err := c.apply(ctx, &x, in.toolWriteIn); err != nil {
		return toolCustomerDTO{}, err
	}
	for _, p := range in.Contacts {
		x.Contacts = append(x.Contacts, Contact{Name: p.Name, Title: p.Title, Email: p.Email, Phone: p.Phone})
	}
	if !in.Another {
		like, err := c.Like(ctx, x)
		if err != nil {
			return toolCustomerDTO{}, err
		}
		if len(like) > 0 {
			return toolCustomerDTO{}, fmt.Errorf("%w: %s (%s) is like it. Use that one, or set another if it is somebody else", workspace.ErrConflict, like[0].Name, like[0].ID)
		}
	}
	id, err := c.Create(ctx, x)
	if err != nil {
		return toolCustomerDTO{}, err
	}
	return c.toolGet(ctx, toolRefIn{Customer: id})
}

func (c *Customers) toolUpdate(ctx context.Context, in struct {
	toolRefIn
	Name *string `json:"name,omitempty"`
	toolWriteIn
},
) (toolCustomerDTO, error) {
	x, err := c.Named(ctx, in.Customer)
	if err != nil {
		return toolCustomerDTO{}, err
	}
	if in.Name != nil {
		x.Name = *in.Name
	}
	if err := c.apply(ctx, &x, in.toolWriteIn); err != nil {
		return toolCustomerDTO{}, err
	}
	if err := c.Update(ctx, x); err != nil {
		return toolCustomerDTO{}, err
	}
	return c.toolGet(ctx, toolRefIn{Customer: x.ID})
}

func (c *Customers) toolContact(ctx context.Context, in struct {
	toolRefIn
	ID    string  `json:"id,omitempty" jsonschema:"of the contact to change; leave out to add one"`
	Name  *string `json:"name,omitempty"`
	Title *string `json:"title,omitempty"`
	Email *string `json:"email,omitempty"`
	Phone *string `json:"phone,omitempty"`
},
) (toolContactDTO, error) {
	x, err := c.Named(ctx, in.Customer)
	if err != nil {
		return toolContactDTO{}, err
	}
	var p Contact
	if in.ID != "" {
		if p, err = workspace.Pick("contact", in.ID, x.Contacts, func(p Contact) []string { return []string{p.ID, p.Name} }); err != nil {
			return toolContactDTO{}, err
		}
	}
	for to, from := range map[*string]*string{&p.Name: in.Name, &p.Title: in.Title, &p.Email: in.Email, &p.Phone: in.Phone} {
		if from != nil {
			*to = *from
		}
	}
	p.ID, err = c.SetContact(ctx, x.ID, p)
	return toolContactDTO(p), err
}

func (c *Customers) toolArchive(ctx context.Context, in struct {
	ID      string `json:"id"`
	Restore bool   `json:"restore,omitempty" jsonschema:"bring them back instead"`
},
) (struct {
	Archived bool `json:"archived"`
}, error,
) {
	out := struct {
		Archived bool `json:"archived"`
	}{!in.Restore}
	return out, c.Archive(ctx, in.ID, !in.Restore)
}
