// Package paperless talks to the Paperless-ngx REST API.
package paperless

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/Crocmagnon/paperless-autofile/internal/domain/filing"
)

// Client is a Paperless-ngx API client authenticated with an API token. Its errors carry no
// value taken from the documents: they may be shipped to third parties.
type Client struct {
	baseURL string
	token   string
	hc      *http.Client
}

var _ filing.Store = (*Client)(nil)

func New(baseURL, token string, hc *http.Client) (*Client, error) {
	u, err := url.Parse(baseURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, errors.New("not an http or https URL")
	}
	// A followed redirect turns a PATCH into a GET that succeeds without writing anything.
	noRedirect := *hc
	noRedirect.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &Client{baseURL: strings.TrimRight(baseURL, "/"), token: token, hc: &noRedirect}, nil
}

type object struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
}

type tag struct {
	object
	Parent   int   `json:"parent"`
	Inbox    bool  `json:"is_inbox_tag"`
	Children []tag `json:"children"`
}

func (c *Client) Catalog(ctx context.Context) (filing.Catalog, error) {
	var cat filing.Catalog
	var err error
	if cat.Correspondents, err = c.objects(ctx, "/api/correspondents/"); err != nil {
		return cat, err
	}
	if cat.DocumentTypes, err = c.objects(ctx, "/api/document_types/"); err != nil {
		return cat, err
	}
	tags, err := list[tag](ctx, c, "/api/tags/", url.Values{})
	if err != nil {
		return cat, err
	}
	// Nested tags come both under their parent and in the list itself.
	seen := map[int]bool{}
	var flatten func([]tag)
	flatten = func(tags []tag) {
		for _, t := range tags {
			if !seen[t.ID] {
				seen[t.ID] = true
				cat.Tags = append(cat.Tags, filing.Tag{ID: t.ID, Name: t.Name, Parent: t.Parent, Inbox: t.Inbox})
			}
			flatten(t.Children)
		}
	}
	flatten(tags)
	return cat, nil
}

func (c *Client) objects(ctx context.Context, path string) ([]filing.Object, error) {
	found, err := list[object](ctx, c, path, url.Values{})
	objects := make([]filing.Object, len(found))
	for i, o := range found {
		objects[i] = filing.Object{ID: o.ID, Name: o.Name}
	}
	return objects, err
}

type document struct {
	ID    int    `json:"id"`
	Title string `json:"title"`
	// Raw, to tell a missing field from an empty one.
	Content       json.RawMessage `json:"content"`
	FileName      json.RawMessage `json:"original_file_name"`
	Created       string          `json:"created"`
	Added         string          `json:"added"`
	Correspondent int             `json:"correspondent"`
	DocumentType  int             `json:"document_type"`
	Tags          []int           `json:"tags"`
	Modified      string          `json:"modified"`
}

func (c *Client) Documents(ctx context.Context, inbox bool) ([]filing.Document, error) {
	const path = "/api/documents/"
	// Ordered by id, so that a document added while paging goes to the end.
	found, err := list[document](ctx, c, path, url.Values{
		"is_in_inbox": {strconv.FormatBool(inbox)},
		"ordering":    {"id"},
	})
	if err != nil {
		return nil, err
	}
	var docs []filing.Document
	seen := map[int]bool{}
	for _, d := range found {
		if seen[d.ID] {
			continue
		}
		seen[d.ID] = true
		doc, err := d.toDomain()
		if err != nil {
			return nil, fmt.Errorf("GET %s: document %d: %w", path, d.ID, err)
		}
		docs = append(docs, doc)
	}
	return docs, nil
}

func (d document) toDomain() (filing.Document, error) {
	doc := filing.Document{
		ID: d.ID, Title: d.Title, Correspondent: d.Correspondent, DocumentType: d.DocumentType, Tags: d.Tags,
		Modified: d.Modified,
	}
	for _, f := range []struct {
		name string
		raw  json.RawMessage
		into *string
	}{
		{"content", d.Content, &doc.Content},
		{"original_file_name", d.FileName, &doc.FileName},
	} {
		if f.raw == nil {
			return doc, fmt.Errorf("invalid response: no %s field", f.name)
		}
		// null leaves the string empty.
		if err := json.Unmarshal(f.raw, f.into); err != nil {
			return doc, fmt.Errorf("invalid response: %s is not a string", f.name)
		}
	}
	var err error
	if doc.Created, err = time.Parse(time.DateOnly, d.Created); err != nil {
		return doc, errors.New("invalid response: created is not a date")
	}
	// added is a timestamp in the server's time zone: keep the day as the server writes it.
	day, _, _ := strings.Cut(d.Added, "T")
	if doc.Added, err = time.Parse(time.DateOnly, day); err != nil {
		return doc, errors.New("invalid response: added is not a timestamp")
	}
	return doc, nil
}

func (c *Client) Document(ctx context.Context, id int) (filing.Document, error) {
	path := documentPath(id)
	body, err := c.do(ctx, http.MethodGet, path, nil, nil)
	var status *statusError
	if errors.As(err, &status) && status.code == http.StatusNotFound {
		return filing.Document{}, fmt.Errorf("GET %s: %w", path, filing.ErrNotFound)
	}
	if err != nil {
		return filing.Document{}, err
	}
	var d document
	if json.Unmarshal(body, &d) != nil || d.ID != id {
		return filing.Document{}, fmt.Errorf("GET %s: invalid response: not the document", path)
	}
	doc, err := d.toDomain()
	if err != nil {
		return filing.Document{}, fmt.Errorf("GET %s: %w", path, err)
	}
	return doc, nil
}

func (c *Client) Update(ctx context.Context, id int, u filing.Update) error {
	// No owner nor permissions: a PATCH without them leaves both as they are.
	body, err := json.Marshal(struct {
		Created       string `json:"created"`
		Correspondent int    `json:"correspondent"`
		DocumentType  int    `json:"document_type"`
		Title         string `json:"title"`
		Tags          []int  `json:"tags"`
	}{u.Created.Format(time.DateOnly), u.Correspondent, u.DocumentType, u.Title, u.Tags})
	if err != nil {
		return err
	}
	path := documentPath(id)
	answer, err := c.do(ctx, http.MethodPatch, path, nil, body)
	if err != nil {
		return err
	}
	// Anything but the document itself means the change may not have been made.
	var written struct {
		ID int `json:"id"`
	}
	if json.Unmarshal(answer, &written) != nil || written.ID != id {
		return fmt.Errorf("PATCH %s: invalid response: not the document", path)
	}
	return nil
}

func documentPath(id int) string { return "/api/documents/" + strconv.Itoa(id) + "/" }

// list reads all the pages of a list. It counts the pages itself rather than following the next
// link, whose host and scheme are what the server believes them to be.
func list[T any](ctx context.Context, c *Client, path string, query url.Values) ([]T, error) {
	var all []T
	query.Set("page_size", "100")
	for page := 1; ; page++ {
		query.Set("page", strconv.Itoa(page))
		body, err := c.do(ctx, http.MethodGet, path, query, nil)
		if err != nil {
			return nil, err
		}
		var p struct {
			Next    *string `json:"next"`
			Results *[]T    `json:"results"` // nil when absent, unlike an empty list
		}
		if err := json.Unmarshal(body, &p); err != nil || p.Results == nil {
			return nil, fmt.Errorf("GET %s: invalid response", path)
		}
		all = append(all, *p.Results...)
		if p.Next == nil {
			return all, nil
		}
	}
}

// do returns the body of a 2xx answer.
func (c *Client) do(ctx context.Context, method, path string, query url.Values, body []byte) ([]byte, error) {
	fail := func(err error) ([]byte, error) {
		return nil, fmt.Errorf("%s %s: %w", method, path, err)
	}
	target := c.baseURL + path
	if query != nil {
		target += "?" + query.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, method, target, bytes.NewReader(body))
	if err != nil {
		return fail(networkError(err))
	}
	req.Header.Set("Authorization", "Token "+c.token)
	req.Header.Set("Accept", "application/json; version=9")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.hc.Do(req)
	if err != nil {
		return fail(networkError(err))
	}
	defer func() { _ = resp.Body.Close() }()
	answer, err := io.ReadAll(resp.Body)
	if err != nil {
		return fail(networkError(err))
	}
	if resp.StatusCode/100 != 2 {
		return fail(newStatusError(resp.StatusCode, answer))
	}
	return answer, nil
}

// networkError reduces an error to a fixed category: the original quotes the host, its address or
// what the server sent.
func networkError(err error) error {
	var timeout interface{ Timeout() bool }
	var dns *net.DNSError
	switch {
	case errors.Is(err, context.Canceled):
		return errors.New("cancelled")
	case errors.As(err, &timeout) && timeout.Timeout():
		return errors.New("timed out")
	case errors.Is(err, syscall.ECONNREFUSED):
		return errors.New("connection refused")
	case errors.As(err, &dns) && dns.IsNotFound:
		return errors.New("host not found")
	}
	return errors.New("network or protocol error")
}

// statusError keeps only the keys of an error object: the values may quote the request.
type statusError struct {
	code int
	keys []string
}

func newStatusError(code int, body []byte) *statusError {
	var object map[string]json.RawMessage
	if json.Unmarshal(body, &object) != nil {
		return &statusError{code: code}
	}
	return &statusError{code: code, keys: slices.Sorted(maps.Keys(object))}
}

func (e *statusError) Error() string {
	if len(e.keys) == 0 {
		return fmt.Sprintf("status %d", e.code)
	}
	return fmt.Sprintf("status %d (keys: %s)", e.code, strings.Join(e.keys, ", "))
}
