// Package herald runs the modules for a set of posts.
package herald

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/cybernewt/herald/internal/module"
	"github.com/cybernewt/herald/internal/post"
	"github.com/cybernewt/herald/internal/sent"
)

// Herald runs publishers and announcers. Every field but DryRun is needed; Store only if there are announcers.
type Herald struct {
	Publishers []module.Publisher
	Announcers []module.Announcer
	// Store keeps the record of announcements.
	Store sent.Store
	HTTP  *http.Client
	// Getenv reads an environment variable, for the modules' secrets.
	Getenv func(name string) string
	Now    func() time.Time
	// Log writes one line to the log.
	Log func(format string, args ...any)
	// DryRun says what would happen, and does none of it.
	DryRun bool
}

var namePattern = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

// errRecord means the record of announcements can no longer be relied on, so nothing more may be announced.
var errRecord = errors.New("stopped announcing")

// Run publishes the snapshot with every publisher, in order, then announces each new post with every announcer.
//
// A publisher that fails stops the run. An announcer that fails does not stop the others, and the error returned at
// the end names each failure.
func (h *Herald) Run(ctx context.Context, snapshot post.Snapshot) error {
	if err := h.check(); err != nil {
		return err
	}
	h.Log("%d published posts at commit %s", len(snapshot.Posts), snapshot.Commit)
	for _, publisher := range h.Publishers {
		if err := h.publish(ctx, publisher, snapshot); err != nil {
			return fmt.Errorf("%s: %w", publisher.Name(), err)
		}
	}
	if len(h.Announcers) == 0 {
		return nil
	}
	record, err := sent.Open(ctx, h.Store)
	if err != nil {
		return err
	}
	var failures []error
	for _, announcer := range h.Announcers {
		err := h.announceNew(ctx, announcer, snapshot, record)
		if err != nil {
			failures = append(failures, err)
		}
		if errors.Is(err, errRecord) {
			break
		}
	}
	return errors.Join(failures...)
}

// check finds mistakes in how the modules are set up, before any of them runs.
func (h *Herald) check() error {
	var problems []error
	seen := map[string]bool{}
	name := func(m module.Module) {
		if !namePattern.MatchString(m.Name()) {
			problems = append(problems, fmt.Errorf("module name %q must be lowercase words joined by hyphens", m.Name()))
		}
		if seen[m.Name()] {
			problems = append(problems, fmt.Errorf("two modules are named %q", m.Name()))
		}
		seen[m.Name()] = true
	}
	for _, publisher := range h.Publishers {
		name(publisher)
	}
	for _, announcer := range h.Announcers {
		name(announcer)
		if announcer.Since().IsZero() {
			problems = append(problems, fmt.Errorf("%s: Since must say when the module starts, or it would announce every old post", announcer.Name()))
		}
	}
	return errors.Join(problems...)
}

func (h *Herald) publish(ctx context.Context, publisher module.Publisher, snapshot post.Snapshot) error {
	tools, err := h.tools(publisher)
	if h.DryRun {
		h.Log("%s: would publish %d posts%s", publisher.Name(), len(snapshot.Posts), but(err))
		return nil
	}
	if err != nil {
		return err
	}
	if err := publisher.Publish(ctx, snapshot, tools); err != nil {
		return err
	}
	h.Log("%s: published", publisher.Name())
	return nil
}

// announceNew announces every post that is new to the announcer, oldest first.
func (h *Herald) announceNew(ctx context.Context, announcer module.Announcer, snapshot post.Snapshot, record *sent.Record) error {
	name := announcer.Name()
	var due []post.Post
	for _, p := range snapshot.Posts {
		entry, known := record.Get(name, p.Slug)
		switch {
		case known && entry.Status == sent.Sending:
			h.Log("warning: %s: %s may or may not have been announced on %s. Check, then correct %s",
				name, p.Slug, entry.At.Format(time.DateOnly), sent.FileName)
		case !known && !p.Published.Before(announcer.Since()):
			due = append(due, p)
		}
	}
	if len(due) == 0 {
		h.Log("%s: nothing new to announce", name)
		return nil
	}
	tools, err := h.tools(announcer)
	if h.DryRun {
		for _, p := range due {
			h.Log("%s: would announce %s%s", name, p.Slug, but(err))
		}
		return nil
	}
	if err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	var failures []error
	for _, p := range due {
		err := h.announce(ctx, announcer, p, tools, record)
		if err != nil {
			failures = append(failures, fmt.Errorf("%s: %s: %w", name, p.Slug, err))
		}
		if errors.Is(err, errRecord) {
			break
		}
	}
	return errors.Join(failures...)
}

// announce announces one post. The record is saved before and after, so if herald dies in between, the next run knows
// that the announcement may have gone out, and does not repeat it.
func (h *Herald) announce(ctx context.Context, announcer module.Announcer, p post.Post, tools module.Tools, record *sent.Record) error {
	name := announcer.Name()
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := record.Set(ctx, name, p.Slug, sent.Entry{Status: sent.Sending, At: h.Now().UTC()}); err != nil {
		return fmt.Errorf("%w, and this post was not announced: %w", errRecord, err)
	}
	url, err := announcer.Announce(ctx, p, tools)

	// What happened must be saved even if the run is being cancelled.
	ctx = context.WithoutCancel(ctx)
	if module.IsNotSent(err) {
		if saveErr := record.Remove(ctx, name, p.Slug); saveErr != nil {
			return fmt.Errorf("%w: %w: %w", errRecord, err, saveErr)
		}
		return fmt.Errorf("not sent, and will be tried again on the next run: %w", err)
	}
	if err != nil {
		return fmt.Errorf("may or may not have been sent, and will not be tried again: %w", err)
	}
	if err := record.Set(ctx, name, p.Slug, sent.Entry{Status: sent.Sent, At: h.Now().UTC(), URL: url}); err != nil {
		return fmt.Errorf("%w, though this post was announced: %w", errRecord, err)
	}
	h.Log("%s: announced %s %s", name, p.Slug, url)
	return nil
}

// tools gives a module what it needs, or an error that names every secret that is not set.
func (h *Herald) tools(m module.Module) (module.Tools, error) {
	secrets := map[string]string{}
	var missing []string
	for _, name := range m.Secrets() {
		secrets[name] = h.Getenv(name)
		if secrets[name] == "" {
			missing = append(missing, name)
		}
	}
	tools := module.Tools{
		HTTP:    h.HTTP,
		Secrets: secrets,
		Log:     func(format string, args ...any) { h.Log("%s: %s", m.Name(), fmt.Sprintf(format, args...)) },
	}
	if len(missing) > 0 {
		return tools, fmt.Errorf("not set: %s", strings.Join(missing, ", "))
	}
	return tools, nil
}

// but adds what a dry run found wrong to its line in the log.
func but(err error) string {
	if err == nil {
		return ""
	}
	return ", but " + err.Error()
}
