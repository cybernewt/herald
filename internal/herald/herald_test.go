package herald

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/cybernewt/herald/internal/module"
	"github.com/cybernewt/herald/internal/post"
	"github.com/cybernewt/herald/internal/sent"
)

// fake is a module of either kind.
type fake struct {
	name    string
	secrets []string
	since   time.Time
	calls   []string
	do      func(slug string) (string, error)
}

func (f *fake) Name() string      { return f.name }
func (f *fake) Secrets() []string { return f.secrets }
func (f *fake) Since() time.Time  { return f.since }

func (f *fake) Publish(_ context.Context, snapshot post.Snapshot, tools module.Tools) error {
	_, err := f.call(snapshot.Commit, tools)
	return err
}

func (f *fake) Announce(_ context.Context, p post.Post, tools module.Tools) (string, error) {
	return f.call(p.Slug, tools)
}

func (f *fake) call(what string, tools module.Tools) (string, error) {
	f.calls = append(f.calls, what)
	tools.Log("called with %d secrets", len(tools.Secrets))
	if f.do == nil {
		return "https://example.com/" + what, nil
	}
	return f.do(what)
}

// memory is a Store that fails on the given save, counting from 1.
type memory struct {
	data   []byte
	saves  int
	failOn int
	loaded bool
}

var errOffline = errors.New("offline")

func (m *memory) Load(context.Context) ([]byte, error) {
	m.loaded = true
	if m.failOn < 0 {
		return nil, errOffline
	}
	return m.data, nil
}

func (m *memory) Save(ctx context.Context, data []byte, _ string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if m.saves++; m.saves == m.failOn {
		return errOffline
	}
	m.data = data
	return nil
}

func (m *memory) status(t *testing.T, name, slug string) sent.Status {
	t.Helper()
	record, err := sent.Open(context.Background(), &memory{data: m.data})
	if err != nil {
		t.Fatal(err)
	}
	entry, _ := record.Get(name, slug)
	return entry.Status
}

func day(n int) time.Time { return time.Date(2026, 12, n, 0, 0, 0, 0, time.UTC) }

var snapshot = post.Snapshot{Commit: "c1", Posts: []post.Post{
	{Slug: "old", Published: day(1)},
	{Slug: "one", Published: day(10)},
	{Slug: "two", Published: day(11)},
}}

// setup gives a Herald for the modules, its store, and a function that gives its log so far.
func setup(publishers []module.Publisher, announcers ...module.Announcer) (*Herald, *memory, func() string) {
	store := &memory{}
	var log strings.Builder
	return &Herald{
		Publishers: publishers,
		Announcers: announcers,
		Store:      store,
		Getenv:     func(name string) string { return map[string]string{"TOKEN": "abc"}[name] },
		Now:        func() time.Time { return day(12) },
		Log:        func(format string, args ...any) { fmt.Fprintf(&log, format+"\n", args...) },
	}, store, log.String
}

func expectCalls(t *testing.T, f *fake, want ...string) {
	t.Helper()
	if fmt.Sprint(f.calls) != fmt.Sprint(want) {
		t.Errorf("%s was called for %v, want %v", f.name, f.calls, want)
	}
}

func expectError(t *testing.T, err error, wants ...string) {
	t.Helper()
	if err == nil {
		t.Fatal("no error")
	}
	for _, want := range wants {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("%q is not in the error: %v", want, err)
		}
	}
}

func TestEachNewPostIsAnnouncedOnce(t *testing.T) {
	site := &fake{name: "site"}
	news := &fake{name: "news", since: day(10), secrets: []string{"TOKEN"}}
	h, store, log := setup([]module.Publisher{site}, news)
	for range 2 {
		if err := h.Run(context.Background(), snapshot); err != nil {
			t.Fatal(err)
		}
	}
	expectCalls(t, site, "c1", "c1")
	expectCalls(t, news, "one", "two") // Not "old", and nothing twice.
	if got := store.status(t, "news", "two"); got != sent.Sent {
		t.Errorf("recorded as %q", got)
	}
	for _, line := range []string{"site: published", "news: called with 1 secrets", "news: announced one https://example.com/one", "news: nothing new"} {
		if !strings.Contains(log(), line) {
			t.Errorf("%q is not in the log:\n%s", line, log())
		}
	}
}

func TestNothingIsAnnouncedWhenPublishingFails(t *testing.T) {
	first := &fake{name: "first", do: func(string) (string, error) { return "", errOffline }}
	second := &fake{name: "second"}
	news := &fake{name: "news", since: day(10)}
	h, store, _ := setup([]module.Publisher{first, second}, news)
	expectError(t, h.Run(context.Background(), snapshot), "first: offline")
	expectCalls(t, second)
	expectCalls(t, news)
	if store.loaded {
		t.Error("the record was loaded")
	}
}

func TestTheRecordIsNotNeededWithoutAnnouncers(t *testing.T) {
	h, store, _ := setup([]module.Publisher{&fake{name: "site"}})
	if err := h.Run(context.Background(), snapshot); err != nil || store.loaded {
		t.Errorf("error %v, record loaded %v", err, store.loaded)
	}
}

func TestOneAnnouncerFailingDoesNotStopTheOthers(t *testing.T) {
	bad := &fake{name: "bad", since: day(10), do: func(slug string) (string, error) {
		if slug == "one" {
			return "", module.NotSent(errors.New("refused"))
		}
		return "", errors.New("timed out")
	}}
	good := &fake{name: "good", since: day(10)}
	h, store, log := setup(nil, bad, good)
	expectError(t, h.Run(context.Background(), snapshot), "bad: one: not sent", "refused", "bad: two: may or may not", "timed out")
	expectCalls(t, good, "one", "two")

	// The one that was certainly not sent is tried again. The unclear one is pointed out, and left alone.
	bad.calls, bad.do = nil, nil
	if err := h.Run(context.Background(), snapshot); err != nil {
		t.Fatal(err)
	}
	expectCalls(t, bad, "one")
	if !strings.Contains(log(), "warning: bad: two may or may not have been announced on 2026-12-12") {
		t.Errorf("no warning in the log:\n%s", log())
	}
	if got := store.status(t, "bad", "two"); got != sent.Sending {
		t.Errorf("recorded as %q", got)
	}
}

func TestAnnouncingStopsWhenTheRecordCannotBeSaved(t *testing.T) {
	refuse := func(string) (string, error) { return "", module.NotSent(errors.New("refused")) }
	for name, test := range map[string]struct {
		failOn int
		do     func(string) (string, error)
		calls  []string
		want   string
	}{
		"loading":           {-1, nil, nil, "could not load"},
		"before sending":    {1, nil, nil, "this post was not announced"},
		"after sending":     {2, nil, []string{"one"}, "though this post was announced"},
		"after not sending": {2, refuse, []string{"one"}, "refused"},
	} {
		t.Run(name, func(t *testing.T) {
			first := &fake{name: "first", since: day(10), do: test.do}
			second := &fake{name: "second", since: day(10)}
			h, store, _ := setup(nil, first, second)
			store.failOn = test.failOn
			expectError(t, h.Run(context.Background(), snapshot), test.want, "offline")
			expectCalls(t, first, test.calls...)
			expectCalls(t, second)
		})
	}
}

func TestCancellingFinishesTheRecordAndSendsNoMore(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	news := &fake{name: "news", since: day(10), do: func(string) (string, error) {
		cancel()
		return "", nil
	}}
	h, store, _ := setup(nil, news)
	expectError(t, h.Run(ctx, snapshot), "two: context canceled")
	expectCalls(t, news, "one")
	if got := store.status(t, "news", "one"); got != sent.Sent {
		t.Errorf("recorded as %q", got)
	}
}

func TestMissingSecrets(t *testing.T) {
	site := &fake{name: "site", secrets: []string{"TOKEN", "SITE_KEY", "SITE_ID"}}
	news := &fake{name: "news", since: day(10), secrets: []string{"NEWS_KEY"}}

	h, _, _ := setup([]module.Publisher{site})
	expectError(t, h.Run(context.Background(), snapshot), "site: not set: SITE_KEY, SITE_ID")
	h, store, _ := setup(nil, news)
	expectError(t, h.Run(context.Background(), snapshot), "news: not set: NEWS_KEY")
	if store.saves != 0 {
		t.Error("something was recorded")
	}
	expectCalls(t, site)
	expectCalls(t, news)
}

func TestDryRunOnlySaysWhatWouldHappen(t *testing.T) {
	site := &fake{name: "site"}
	news := &fake{name: "news", since: day(11), secrets: []string{"NEWS_KEY"}}
	h, store, log := setup([]module.Publisher{site}, news)
	h.DryRun = true
	if err := h.Run(context.Background(), snapshot); err != nil {
		t.Fatal(err)
	}
	expectCalls(t, site)
	expectCalls(t, news)
	if store.saves != 0 {
		t.Error("something was recorded")
	}
	want := "3 published posts at commit c1\nsite: would publish 3 posts\nnews: would announce two, but not set: NEWS_KEY\n"
	if log() != want {
		t.Errorf("got log:\n%swant:\n%s", log(), want)
	}
}

func TestMistakesInTheSetupAreFoundFirst(t *testing.T) {
	site := &fake{name: "site"}
	h, _, _ := setup([]module.Publisher{site}, &fake{name: "site", since: day(1)}, &fake{name: "Hacker News"})
	expectError(t, h.Run(context.Background(), snapshot),
		`two modules are named "site"`, `"Hacker News" must be lowercase`, "Hacker News: Since must say")
	expectCalls(t, site)
}
