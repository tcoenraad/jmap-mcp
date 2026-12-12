package jmapc

import (
	"context"
	"encoding/json"

	"sarak.sh/mikluko/jmap"
)

// CapCalendars is the JMAP for Calendars capability (draft-ietf-jmap-calendars).
// The mikluko/jmap module has no calendar types, so the methods this project uses are defined here.
const CapCalendars jmap.URI = "urn:ietf:params:jmap:calendars"

func init() {
	jmap.RegisterMethod("Calendar/get", func() jmap.MethodResponse { return &CalendarGetResponse{} })
	jmap.RegisterMethod("CalendarEvent/get", func() jmap.MethodResponse { return &CalendarEventGetResponse{} })
	jmap.RegisterMethod("CalendarEvent/query", func() jmap.MethodResponse { return &CalendarEventQueryResponse{} })
	jmap.RegisterMethod("CalendarEvent/set", func() jmap.MethodResponse { return &CalendarEventSetResponse{} })
	jmap.RegisterMethod("ParticipantIdentity/get", func() jmap.MethodResponse { return &ParticipantIdentityGetResponse{} })
}

// CalendarAccount returns the primary calendars account id, falling back to the mail account.
func (c *Client) CalendarAccount(ctx context.Context) (jmap.ID, error) {
	s, err := c.Session(ctx)
	if err != nil {
		return "", err
	}
	if id, ok := s.PrimaryAccounts[CapCalendars]; ok {
		return id, nil
	}
	return c.MailAccount(ctx)
}

// Calendar is the subset of a JMAP Calendar this project reads.
type Calendar struct {
	ID          jmap.ID         `json:"id"`
	Name        string          `json:"name"`
	Description *string         `json:"description,omitempty"`
	Color       *string         `json:"color,omitempty"`
	TimeZone    *string         `json:"timeZone,omitempty"`
	IsDefault   bool            `json:"isDefault,omitempty"`
	IsVisible   bool            `json:"isVisible,omitempty"`
	MyRights    *CalendarRights `json:"myRights,omitempty"`
}

// CalendarRights are the rights of the user on a calendar.
type CalendarRights struct {
	MayReadItems bool `json:"mayReadItems"`
	MayWriteAll  bool `json:"mayWriteAll"`
	MayWriteOwn  bool `json:"mayWriteOwn"`
	MayRSVP      bool `json:"mayRSVP"`
}

// CalendarGet is Calendar/get.
type CalendarGet struct {
	Account jmap.ID   `json:"accountId"`
	IDs     []jmap.ID `json:"ids,omitempty"`
}

func (m *CalendarGet) Name() string         { return "Calendar/get" }
func (m *CalendarGet) Requires() []jmap.URI { return []jmap.URI{CapCalendars} }

// CalendarGetResponse is the response to Calendar/get.
type CalendarGetResponse struct {
	List     []*Calendar `json:"list"`
	NotFound []jmap.ID   `json:"notFound"`
}

// CalendarEventFilter is a CalendarEvent/query FilterCondition.
// After and Before are UTCDate or, with the query's TimeZone, LocalDateTime values.
type CalendarEventFilter struct {
	InCalendar jmap.ID `json:"inCalendar,omitempty"`
	After      string  `json:"after,omitempty"`
	Before     string  `json:"before,omitempty"`
	Text       string  `json:"text,omitempty"`
}

// CalendarEventSort is a CalendarEvent/query comparator.
type CalendarEventSort struct {
	Property    string `json:"property"`
	IsAscending bool   `json:"isAscending"`
}

// CalendarEventQuery is CalendarEvent/query.
type CalendarEventQuery struct {
	Account           jmap.ID              `json:"accountId"`
	Filter            *CalendarEventFilter `json:"filter,omitempty"`
	Sort              []*CalendarEventSort `json:"sort,omitempty"`
	Position          int64                `json:"position,omitempty"`
	Limit             uint64               `json:"limit,omitempty"`
	CalculateTotal    bool                 `json:"calculateTotal,omitempty"`
	ExpandRecurrences bool                 `json:"expandRecurrences,omitempty"`
	TimeZone          string               `json:"timeZone,omitempty"`
}

func (m *CalendarEventQuery) Name() string         { return "CalendarEvent/query" }
func (m *CalendarEventQuery) Requires() []jmap.URI { return []jmap.URI{CapCalendars} }

// CalendarEventQueryResponse is the response to CalendarEvent/query.
type CalendarEventQueryResponse struct {
	IDs      []jmap.ID `json:"ids"`
	Position int64     `json:"position"`
	Total    uint64    `json:"total"`
}

// CalendarEventGet is CalendarEvent/get. The ids may come from a previous query.
type CalendarEventGet struct {
	Account    jmap.ID               `json:"accountId"`
	IDs        []jmap.ID             `json:"ids,omitempty"`
	IDsRef     *jmap.ResultReference `json:"#ids,omitempty"`
	Properties []string              `json:"properties,omitempty"`
	TimeZone   string                `json:"timeZone,omitempty"`
}

func (m *CalendarEventGet) Name() string         { return "CalendarEvent/get" }
func (m *CalendarEventGet) Requires() []jmap.URI { return []jmap.URI{CapCalendars} }

// CalendarEventGetResponse is the response to CalendarEvent/get.
// Events stay raw JSCalendar objects, whose properties vary between servers and draft revisions.
type CalendarEventGetResponse struct {
	List     []map[string]json.RawMessage `json:"list"`
	NotFound []jmap.ID                    `json:"notFound"`
}

// CalendarEventSet is CalendarEvent/set. Events are JSCalendar objects.
// SendSchedulingMessages false keeps the server from emailing participants (iTIP).
type CalendarEventSet struct {
	Account                jmap.ID                    `json:"accountId"`
	Create                 map[jmap.ID]map[string]any `json:"create,omitempty"`
	Update                 map[jmap.ID]map[string]any `json:"update,omitempty"`
	Destroy                []jmap.ID                  `json:"destroy,omitempty"`
	SendSchedulingMessages bool                       `json:"sendSchedulingMessages"`
}

func (m *CalendarEventSet) Name() string         { return "CalendarEvent/set" }
func (m *CalendarEventSet) Requires() []jmap.URI { return []jmap.URI{CapCalendars} }

// CalendarEventSetResponse is the response to CalendarEvent/set.
type CalendarEventSetResponse struct {
	Created      map[jmap.ID]*CreatedEvent   `json:"created"`
	NotCreated   map[jmap.ID]*jmap.SetError  `json:"notCreated"`
	Updated      map[jmap.ID]json.RawMessage `json:"updated"`
	NotUpdated   map[jmap.ID]*jmap.SetError  `json:"notUpdated"`
	Destroyed    []jmap.ID                   `json:"destroyed"`
	NotDestroyed map[jmap.ID]*jmap.SetError  `json:"notDestroyed"`
}

// CreatedEvent holds the server-set properties of a created event.
type CreatedEvent struct {
	ID  jmap.ID `json:"id"`
	UID string  `json:"uid"`
}

// ParticipantIdentity is an address the user takes part in events with.
type ParticipantIdentity struct {
	ID              jmap.ID `json:"id"`
	Name            string  `json:"name"`
	CalendarAddress string  `json:"calendarAddress"`
	IsDefault       bool    `json:"isDefault"`
}

// ParticipantIdentityGet is ParticipantIdentity/get.
type ParticipantIdentityGet struct {
	Account jmap.ID `json:"accountId"`
}

func (m *ParticipantIdentityGet) Name() string         { return "ParticipantIdentity/get" }
func (m *ParticipantIdentityGet) Requires() []jmap.URI { return []jmap.URI{CapCalendars} }

// ParticipantIdentityGetResponse is the response to ParticipantIdentity/get.
type ParticipantIdentityGetResponse struct {
	List []*ParticipantIdentity `json:"list"`
}

// Principal capabilities (RFC 9670 and the availability extension of JMAP for Calendars).
const (
	CapPrincipals   jmap.URI = "urn:ietf:params:jmap:principals"
	CapMailShare    jmap.URI = "urn:ietf:params:jmap:mail:share"
	CapAvailability jmap.URI = "urn:ietf:params:jmap:principals:availability"
)

func init() {
	jmap.RegisterMethod("Principal/query", func() jmap.MethodResponse { return &PrincipalQueryResponse{} })
	jmap.RegisterMethod("Principal/getAvailability", func() jmap.MethodResponse { return &AvailabilityResponse{} })
}

// PrincipalQuery is Principal/query by email address.
type PrincipalQuery struct {
	Account jmap.ID          `json:"accountId"`
	Filter  *PrincipalFilter `json:"filter,omitempty"`
}

// PrincipalFilter is a Principal/query FilterCondition.
type PrincipalFilter struct {
	Email string `json:"email,omitempty"`
}

func (m *PrincipalQuery) Name() string         { return "Principal/query" }
func (m *PrincipalQuery) Requires() []jmap.URI { return []jmap.URI{CapPrincipals} }

// PrincipalQueryResponse is the response to Principal/query.
type PrincipalQueryResponse struct {
	IDs []jmap.ID `json:"ids"`
}

// GetAvailability is Principal/getAvailability.
type GetAvailability struct {
	Account  jmap.ID `json:"accountId"`
	ID       jmap.ID `json:"id"`
	UTCStart string  `json:"utcStart"`
	UTCEnd   string  `json:"utcEnd"`
}

func (m *GetAvailability) Name() string         { return "Principal/getAvailability" }
func (m *GetAvailability) Requires() []jmap.URI { return []jmap.URI{CapPrincipals, CapAvailability} }

// AvailabilityResponse lists the busy periods of a principal.
type AvailabilityResponse struct {
	List []*BusyPeriod `json:"list"`
}

// BusyPeriod is a busy time range; BusyStatus is confirmed, tentative or unavailable.
type BusyPeriod struct {
	UTCStart   string `json:"utcStart"`
	UTCEnd     string `json:"utcEnd"`
	BusyStatus string `json:"busyStatus"`
}
