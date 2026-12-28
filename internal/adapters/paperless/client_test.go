package paperless

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/Crocmagnon/paperless-autofile/internal/domain/filing"
)

const token = "s3cr3t-token"

func server(t *testing.T, h http.HandlerFunc) *Client {
	t.Helper()
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Token "+token || r.Header.Get("Accept") != "application/json; version=9" {
			t.Errorf("headers %v", r.Header)
		}
		h(w, r)
	}))
	t.Cleanup(s.Close)
	c, err := New(s.URL+"/", token, s.Client())
	if err != nil {
		t.Fatal(err)
	}
	return c
}

const docJSON = `{"id":%ID%,"title":"scan","content":"text","original_file_name":"a.pdf",
	"created":"2026-04-15","added":"2026-04-20T23:30:00.123456+02:00",
	"correspondent":null,"document_type":3,"tags":[1,2]}`

func doc(id string) string { return strings.ReplaceAll(docJSON, "%ID%", id) }

func TestDocumentsReadsEveryPage(t *testing.T) {
	var queries []string
	c := server(t, func(w http.ResponseWriter, r *http.Request) {
		queries = append(queries, r.URL.Path+"?"+r.URL.RawQuery)
		// The next link points elsewhere and must not be followed.
		if r.URL.Query().Get("page") == "1" {
			_, _ = fmt.Fprint(w, `{"next":"http://elsewhere.invalid/?page=2","results":[`+doc("1")+`]}`)
			return
		}
		_, _ = fmt.Fprint(w, `{"next":null,"results":[`+doc("1")+`,`+doc("2")+`]}`)
	})
	docs, err := c.Documents(context.Background(), true)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"/api/documents/?is_in_inbox=true&ordering=id&page=1&page_size=100",
		"/api/documents/?is_in_inbox=true&ordering=id&page=2&page_size=100",
	}
	if !slices.Equal(queries, want) {
		t.Errorf("queries %q", queries)
	}
	if len(docs) != 2 || docs[1].ID != 2 {
		t.Fatalf("docs %+v", docs)
	}
	d := docs[0]
	if d.FileName != "a.pdf" || d.Content != "text" || d.Title != "scan" || d.DocumentType != 3 || d.Correspondent != 0 ||
		!slices.Equal(d.Tags, []int{1, 2}) ||
		d.Created != time.Date(2026, 4, 15, 0, 0, 0, 0, time.UTC) || d.Added != time.Date(2026, 4, 20, 0, 0, 0, 0, time.UTC) {
		t.Errorf("doc %+v", d)
	}
}

func TestDocumentsFailsWithoutContentOrFileName(t *testing.T) {
	for _, field := range []string{"content", "original_file_name"} {
		c := server(t, func(w http.ResponseWriter, _ *http.Request) {
			_, _ = fmt.Fprint(w, `{"next":null,"results":[`+strings.Replace(doc("1"), `"`+field+`"`, `"x"`, 1)+`]}`)
		})
		if _, err := c.Documents(context.Background(), false); err == nil || !strings.Contains(err.Error(), field) {
			t.Errorf("%s: %v", field, err)
		}
	}
}

func TestCatalogFlattensNestedTags(t *testing.T) {
	c := server(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/tags/":
			_, _ = fmt.Fprint(w, `{"next":null,"results":[
				{"id":1,"name":"money","parent":null,"is_inbox_tag":false,"children":[
					{"id":2,"name":"bank","parent":1,"is_inbox_tag":false,"children":[
						{"id":3,"name":"deep","parent":2,"is_inbox_tag":false}]}]},
				{"id":2,"name":"bank","parent":1,"is_inbox_tag":false},
				{"id":4,"name":"inbox","parent":null,"is_inbox_tag":true}]}`)
		case "/api/correspondents/":
			_, _ = fmt.Fprint(w, `{"next":null,"results":[{"id":5,"name":"Acme Corp"}]}`)
		case "/api/document_types/":
			_, _ = fmt.Fprint(w, `{"next":null,"results":[{"id":6,"name":"Invoice"}]}`)
		}
	})
	cat, err := c.Catalog(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	wantTags := []filing.Tag{
		{ID: 1, Name: "money"}, {ID: 2, Name: "bank", Parent: 1}, {ID: 3, Name: "deep", Parent: 2},
		{ID: 4, Name: "inbox", Inbox: true},
	}
	if !slices.Equal(cat.Tags, wantTags) {
		t.Errorf("tags %+v", cat.Tags)
	}
	if !slices.Equal(cat.Correspondents, []filing.Object{{ID: 5, Name: "Acme Corp"}}) ||
		!slices.Equal(cat.DocumentTypes, []filing.Object{{ID: 6, Name: "Invoice"}}) {
		t.Errorf("catalog %+v", cat)
	}
}

func TestUpdateSendsOnlyTheFiledFields(t *testing.T) {
	var body map[string]any
	var request string
	c := server(t, func(w http.ResponseWriter, r *http.Request) {
		request = r.Method + " " + r.URL.Path
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		_, _ = fmt.Fprint(w, `{"id":12}`)
	})
	err := c.Update(context.Background(), 12, filing.Update{
		Created: time.Date(2026, 4, 15, 0, 0, 0, 0, time.UTC), Correspondent: 5, DocumentType: 6, Title: "T", Tags: []int{1},
	})
	if err != nil {
		t.Fatal(err)
	}
	if request != "PATCH /api/documents/12/" {
		t.Errorf("request %s", request)
	}
	got, _ := json.Marshal(body) // map keys come out sorted
	if want := `{"correspondent":5,"created":"2026-04-15","document_type":6,"tags":[1],"title":"T"}`; string(got) != want {
		t.Errorf("body %s", got)
	}
}

func TestErrorsCarryNoValues(t *testing.T) {
	for name, tc := range map[string]struct {
		status int
		body   string
		want   string
	}{
		"object":    {400, `{"title":["secret ` + token + `"],"detail":"secret"}`, "status 400 (keys: detail, title)"},
		"text":      {502, "secret " + token, "status 502"},
		"redirect":  {301, "", "status 301"},
		"not json":  {200, "secret", "invalid response"},
		"bad value": {200, `{"next":null,"results":[{"id":1,"content":"","original_file_name":"","created":"secret"}]}`, "invalid response"},
	} {
		c := server(t, func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Location", "/secret")
			w.WriteHeader(tc.status)
			_, _ = fmt.Fprint(w, tc.body)
		})
		_, err := c.Documents(context.Background(), true)
		if err == nil {
			t.Errorf("%s: no error", name)
			continue
		}
		msg := err.Error()
		if !strings.HasPrefix(msg, "GET /api/documents/: ") || !strings.Contains(msg, tc.want) ||
			strings.Contains(msg, "secret") || strings.Contains(msg, token) || strings.Contains(msg, "?") {
			t.Errorf("%s: %s", name, msg)
		}
	}
}

func TestUnreachableServer(t *testing.T) {
	c, err := New("http://127.0.0.1:1", token, &http.Client{})
	if err != nil {
		t.Fatal(err)
	}
	_, err = c.Documents(context.Background(), true)
	if err == nil || strings.Contains(err.Error(), "?") || strings.Contains(err.Error(), token) {
		t.Errorf("%v", err)
	}
}

func TestNewRejectsBadURLs(t *testing.T) {
	for _, u := range []string{"", "paperless.invalid", "ftp://paperless.invalid", "http://", "http://[::1"} {
		if _, err := New(u, token, &http.Client{}); err == nil {
			t.Errorf("%q accepted", u)
		}
	}
}

func TestUnexpectedSuccessIsAnError(t *testing.T) {
	for _, body := range []string{``, `{}`, `null`, `[]`, `{"next":null}`, `{"results":null}`, `{"id":99}`, `{"id":"12"}`} {
		c := server(t, func(w http.ResponseWriter, _ *http.Request) { _, _ = fmt.Fprint(w, body) })
		if _, err := c.Documents(context.Background(), true); err == nil {
			t.Errorf("list %q: no error", body)
		}
		err := c.Update(context.Background(), 12, filing.Update{})
		if err == nil || !strings.HasPrefix(err.Error(), "PATCH /api/documents/12/: invalid response") {
			t.Errorf("update %q: %v", body, err)
		}
	}
}

func TestDocumentReadsOne(t *testing.T) {
	status, body := http.StatusOK, strings.Replace(doc("12"), `"id"`, `"modified":"2026-04-21T08:00:00Z","id"`, 1)
	c := server(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.String() != "/api/documents/12/" {
			t.Errorf("%s %s", r.Method, r.URL)
		}
		w.WriteHeader(status)
		_, _ = fmt.Fprint(w, body)
	})
	d, err := c.Document(context.Background(), 12)
	if err != nil || d.ID != 12 || d.FileName != "a.pdf" || d.Modified != "2026-04-21T08:00:00Z" {
		t.Errorf("got %+v, %v", d, err)
	}
	status = http.StatusNotFound
	if _, err := c.Document(context.Background(), 12); !errors.Is(err, filing.ErrNotFound) {
		t.Errorf("404: %v", err)
	}
	for _, bad := range []string{`{}`, `null`, ``, doc("13")} {
		status, body = http.StatusOK, bad
		_, err := c.Document(context.Background(), 12)
		if err == nil || errors.Is(err, filing.ErrNotFound) || !strings.HasPrefix(err.Error(), "GET /api/documents/12/: ") {
			t.Errorf("%q: %v", bad, err)
		}
	}
}

type failingTransport struct{ err error }

func (f failingTransport) RoundTrip(*http.Request) (*http.Response, error) { return nil, f.err }

type timeout struct{}

func (timeout) Error() string { return "secret.host took too long" }
func (timeout) Timeout() bool { return true }

func TestNetworkErrorsAreCategories(t *testing.T) {
	for want, cause := range map[string]error{
		"timed out":                 timeout{},
		"connection refused":        &net.OpError{Op: "dial", Addr: &net.TCPAddr{IP: net.IPv4(192, 0, 2, 1)}, Err: os.NewSyscallError("connect", syscall.ECONNREFUSED)},
		"host not found":            &net.DNSError{Err: "no such host", Name: "secret.host", IsNotFound: true},
		"cancelled":                 fmt.Errorf("secret.host: %w", context.Canceled),
		"network or protocol error": errors.New(`malformed HTTP response "secret"`),
	} {
		c, err := New("http://secret.host", token, &http.Client{Transport: failingTransport{cause}})
		if err != nil {
			t.Fatal(err)
		}
		_, err = c.Documents(context.Background(), true)
		if err == nil || err.Error() != "GET /api/documents/: "+want {
			t.Errorf("%s: %v", want, err)
		}
	}
}

func TestMalformedResponsesAreNotQuoted(t *testing.T) {
	for name, answer := range map[string]string{
		"status line": "secret nonsense\r\n\r\n",
		"header":      "HTTP/1.1 200 OK\r\nsecret header\r\n\r\n",
		"chunk":       "HTTP/1.1 200 OK\r\nTransfer-Encoding: chunked\r\n\r\nsecret\r\n",
	} {
		c := server(t, func(w http.ResponseWriter, _ *http.Request) {
			conn, _, err := w.(http.Hijacker).Hijack()
			if err != nil {
				t.Error(err)
				return
			}
			_, _ = fmt.Fprint(conn, answer)
			_ = conn.Close()
		})
		_, err := c.Documents(context.Background(), true)
		if err == nil || err.Error() != "GET /api/documents/: network or protocol error" {
			t.Errorf("%s: %v", name, err)
		}
	}
}
