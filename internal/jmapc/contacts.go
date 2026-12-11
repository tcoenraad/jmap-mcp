package jmapc

import (
	"context"
	"encoding/json"

	"github.com/mikluko/jmap"
)

// CapContacts is JMAP for Contacts (RFC 9610), with JSContact cards (RFC 9553).
const CapContacts jmap.URI = "urn:ietf:params:jmap:contacts"

func init() {
	jmap.RegisterMethod("AddressBook/get", func() jmap.MethodResponse { return &AddressBookGetResponse{} })
	jmap.RegisterMethod("ContactCard/query", func() jmap.MethodResponse { return &ContactCardQueryResponse{} })
	jmap.RegisterMethod("ContactCard/get", func() jmap.MethodResponse { return &ContactCardGetResponse{} })
	jmap.RegisterMethod("ContactCard/set", func() jmap.MethodResponse { return &ContactCardSetResponse{} })
}

// ContactsAccount returns the primary contacts account id, falling back to the mail account.
func (c *Client) ContactsAccount(ctx context.Context) (jmap.ID, error) {
	s, err := c.Session(ctx)
	if err != nil {
		return "", err
	}
	if id, ok := s.PrimaryAccounts[CapContacts]; ok {
		return id, nil
	}
	return c.MailAccount(ctx)
}

// AddressBook is the subset of a JMAP AddressBook this project reads.
type AddressBook struct {
	ID        jmap.ID `json:"id"`
	Name      string  `json:"name"`
	IsDefault bool    `json:"isDefault"`
	MyRights  *struct {
		MayWrite bool `json:"mayWrite"`
	} `json:"myRights,omitempty"`
}

// AddressBookGet is AddressBook/get.
type AddressBookGet struct {
	Account jmap.ID `json:"accountId"`
}

func (m *AddressBookGet) Name() string         { return "AddressBook/get" }
func (m *AddressBookGet) Requires() []jmap.URI { return []jmap.URI{CapContacts} }

// AddressBookGetResponse is the response to AddressBook/get.
type AddressBookGetResponse struct {
	List []*AddressBook `json:"list"`
}

// ContactCardFilter is a ContactCard/query FilterCondition.
type ContactCardFilter struct {
	InAddressBook jmap.ID `json:"inAddressBook,omitempty"`
	Text          string  `json:"text,omitempty"`
	Email         string  `json:"email,omitempty"`
}

// ContactCardQuery is ContactCard/query.
type ContactCardQuery struct {
	Account        jmap.ID            `json:"accountId"`
	Filter         *ContactCardFilter `json:"filter,omitempty"`
	Position       int64              `json:"position,omitempty"`
	Limit          uint64             `json:"limit,omitempty"`
	CalculateTotal bool               `json:"calculateTotal,omitempty"`
}

func (m *ContactCardQuery) Name() string         { return "ContactCard/query" }
func (m *ContactCardQuery) Requires() []jmap.URI { return []jmap.URI{CapContacts} }

// ContactCardQueryResponse is the response to ContactCard/query.
type ContactCardQueryResponse struct {
	IDs      []jmap.ID `json:"ids"`
	Position int64     `json:"position"`
	Total    uint64    `json:"total"`
}

// ContactCardGet is ContactCard/get; the ids may come from a query.
type ContactCardGet struct {
	Account jmap.ID               `json:"accountId"`
	IDs     []jmap.ID             `json:"ids,omitempty"`
	IDsRef  *jmap.ResultReference `json:"#ids,omitempty"`
}

func (m *ContactCardGet) Name() string         { return "ContactCard/get" }
func (m *ContactCardGet) Requires() []jmap.URI { return []jmap.URI{CapContacts} }

// ContactCardGetResponse keeps the cards as raw JSContact objects.
type ContactCardGetResponse struct {
	List     []map[string]json.RawMessage `json:"list"`
	NotFound []jmap.ID                    `json:"notFound"`
}

// ContactCardSet is ContactCard/set.
type ContactCardSet struct {
	Account jmap.ID                    `json:"accountId"`
	Create  map[jmap.ID]map[string]any `json:"create,omitempty"`
	Update  map[jmap.ID]map[string]any `json:"update,omitempty"`
	Destroy []jmap.ID                  `json:"destroy,omitempty"`
}

func (m *ContactCardSet) Name() string         { return "ContactCard/set" }
func (m *ContactCardSet) Requires() []jmap.URI { return []jmap.URI{CapContacts} }

// ContactCardSetResponse is the response to ContactCard/set.
type ContactCardSetResponse struct {
	Created      map[jmap.ID]*CreatedEvent  `json:"created"`
	NotCreated   map[jmap.ID]*jmap.SetError `json:"notCreated"`
	NotUpdated   map[jmap.ID]*jmap.SetError `json:"notUpdated"`
	Destroyed    []jmap.ID                  `json:"destroyed"`
	NotDestroyed map[jmap.ID]*jmap.SetError `json:"notDestroyed"`
}
