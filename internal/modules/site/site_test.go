package site

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/cybernewt/herald/internal/module"
	"github.com/cybernewt/herald/internal/post"
)

const commit = "0f7b93a0f7b93a0f7b93a0f7b93a0f7b93a0f7b9"

var snapshot = post.Snapshot{Commit: commit, Posts: []post.Post{{Slug: "one"}, {Slug: "two"}}}

// server plays both GitHub and the site. Each answer is used once, and the last one from then on.
type server struct {
	*httptest.Server
	dispatches []int    // Status codes.
	indexes    []string // Bodies. An empty one is a server error.
	got        []string // The dispatches received.
	looks      int
}

func next[T any](answers *[]T) T {
	answer := (*answers)[0]
	if len(*answers) > 1 {
		*answers = (*answers)[1:]
	}
	return answer
}

func start(t *testing.T, dispatches []int, indexes ...string) (*server, *Site, module.Tools) {
	s := &server{dispatches: dispatches, indexes: indexes}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/dispatches" {
			body, _ := io.ReadAll(r.Body)
			s.got = append(s.got, r.Header.Get("Authorization")+" "+string(body))
			w.WriteHeader(next(&s.dispatches))
			return
		}
		s.looks++
		index := next(&s.indexes)
		if index == "" {
			w.WriteHeader(http.StatusServiceUnavailable)
		}
		fmt.Fprint(w, index)
	}))
	t.Cleanup(s.Close)
	site := &Site{DispatchURL: s.URL + "/dispatches", IndexURL: s.URL + "/posts.json", Pause: time.Millisecond, Timeout: 10 * time.Second}
	return s, site, module.Tools{HTTP: s.Client(), Secrets: map[string]string{secret: "abc"}, Log: t.Logf}
}

const (
	before = `{"posts":[{"slug":"one"},{"slug":"removed"}]}`
	after  = `{"posts":[{"slug":"two","title":"Two"},{"slug":"one"}]}`
)

func TestPublishTellsTheSiteAndWaitsUntilThePostsShow(t *testing.T) {
	server, site, tools := start(t, []int{204}, before, "", "not JSON", after)
	if err := site.Publish(context.Background(), snapshot, tools); err != nil {
		t.Fatal(err)
	}
	want := `Bearer abc {"client_payload":{"sha":"` + commit + `"},"event_type":"posts-updated"}`
	if len(server.got) != 1 || server.got[0] != want {
		t.Errorf("sent %q, want %q", server.got, want)
	}
	if server.looks != 4 {
		t.Errorf("looked %d times, want 4", server.looks)
	}
}

func TestPublishTriesAgainAfterAnOutage(t *testing.T) {
	server, site, tools := start(t, []int{502, 500, 204}, after)
	if err := site.Publish(context.Background(), snapshot, tools); err != nil {
		t.Fatal(err)
	}
	if len(server.got) != 3 {
		t.Errorf("sent %d events, want 3", len(server.got))
	}
}

func TestPublishFailsWhenTheSiteCannotBeTold(t *testing.T) {
	for name, test := range map[string]struct {
		status, tries int
	}{
		"refused":     {401, 1},
		"always down": {503, attempts},
	} {
		t.Run(name, func(t *testing.T) {
			server, site, tools := start(t, []int{test.status}, after)
			err := site.Publish(context.Background(), snapshot, tools)
			if err == nil || !strings.Contains(err.Error(), fmt.Sprint("HTTP ", test.status)) {
				t.Errorf("got error %v", err)
			}
			if len(server.got) != test.tries || server.looks != 0 {
				t.Errorf("sent %d events and looked %d times", len(server.got), server.looks)
			}
		})
	}
}

func TestPublishStopsTryingWhenCancelled(t *testing.T) {
	server, site, tools := start(t, []int{503}, after)
	site.Pause = time.Hour
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	if err := site.Publish(ctx, snapshot, tools); err == nil {
		t.Error("no error")
	}
	if len(server.got) != 1 {
		t.Errorf("sent %d events, want 1", len(server.got))
	}
}

func TestPublishSaysWhatIsNotLive(t *testing.T) {
	for name, test := range map[string]struct{ index, want string }{
		"other posts": {before, `missing two, still there "removed"`},
		"site down":   {"", "the site answered HTTP 503"},
		"not a list":  {"<html>", "could not read the site's list"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			_, site, tools := start(t, []int{204}, test.index)
			site.Timeout = 200 * time.Millisecond
			err := site.Publish(context.Background(), snapshot, tools)
			if err == nil || !strings.Contains(err.Error(), test.want) || !strings.Contains(err.Error(), "deadline") {
				t.Errorf("got error %v, want one with %q", err, test.want)
			}
		})
	}
}

func TestPublishWhenTheListCannotBeAskedFor(t *testing.T) {
	closed := httptest.NewServer(nil)
	closed.Close()
	for name, address := range map[string]string{"bad address": "://", "no connection": closed.URL} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			_, site, tools := start(t, []int{204}, after)
			site.IndexURL, site.Timeout, site.Pause = address, 100*time.Millisecond, 10*time.Millisecond
			if err := site.Publish(context.Background(), snapshot, tools); err == nil || !strings.Contains(err.Error(), "not live") {
				t.Errorf("got error %v", err)
			}
		})
	}
}

func TestNewIsTheLiveSite(t *testing.T) {
	site := New()
	if site.Name() != "site" || fmt.Sprint(site.Secrets()) != "[SITE_DISPATCH_TOKEN]" {
		t.Errorf("got %s, %v", site.Name(), site.Secrets())
	}
	if site.IndexURL != "https://cybernewt.net/posts.json" || !strings.HasSuffix(site.DispatchURL, "/cybernewt/site/dispatches") {
		t.Errorf("got %+v", site)
	}
	if site.Pause <= 0 || site.Timeout <= site.Pause {
		t.Errorf("waits %v, every %v", site.Timeout, site.Pause)
	}
}
