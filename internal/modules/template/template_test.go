package template

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/cybernewt/herald/internal/module"
	"github.com/cybernewt/herald/internal/post"
)

var example = post.Post{Slug: "a", URL: "https://cybernewt.net/blog/a", Title: "A title", Summary: "A summary."}

// announce announces the example to a fake that gives the answer, and returns what the fake was sent too.
func announce(t *testing.T, status int, answer string) (url, request string, err error) {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		request = r.Header.Get("Authorization") + " " + string(body)
		w.WriteHeader(status)
		fmt.Fprint(w, answer)
	}))
	defer server.Close()
	module := &Template{Endpoint: server.URL}
	url, err = module.Announce(context.Background(), example, tools(server.Client()))
	return url, request, err
}

func tools(client *http.Client) module.Tools {
	return module.Tools{HTTP: client, Secrets: map[string]string{secret: "abc"}}
}

func TestAnnounce(t *testing.T) {
	url, request, err := announce(t, http.StatusCreated, `{"url":"https://example.com/1"}`)
	if err != nil || url != "https://example.com/1" {
		t.Errorf("got %q, error %v", url, err)
	}
	if want := `Bearer abc {"text":"A title\n\nA summary.\n\nhttps://cybernewt.net/blog/a"}`; request != want {
		t.Errorf("sent %s, want %s", request, want)
	}
}

func TestAnnounceFailures(t *testing.T) {
	for name, test := range map[string]struct {
		status  int
		answer  string
		want    string
		notSent bool
	}{
		"refused":      {403, "no", "HTTP 403", true},
		"server error": {500, "oops", "HTTP 500", false},
		"not JSON":     {200, "oops", "could not read", false},
		"no address":   {200, "{}", "no address", false},
	} {
		t.Run(name, func(t *testing.T) {
			_, _, err := announce(t, test.status, test.answer)
			if err == nil || !strings.Contains(err.Error(), test.want) || module.IsNotSent(err) != test.notSent {
				t.Errorf("got error %v, not sent %v", err, module.IsNotSent(err))
			}
		})
	}
}

func TestSettings(t *testing.T) {
	m := New()
	if m.Name() != "template" || fmt.Sprint(m.Secrets()) != "[TEMPLATE_TOKEN]" || m.Since().IsZero() || !strings.HasPrefix(m.Endpoint, "https://") {
		t.Errorf("got %+v, %s, %v, %v", m, m.Name(), m.Secrets(), m.Since())
	}
}
