// Package site publishes the posts to the site.
//
// The site does the publishing itself. This module tells it which commit of the posts repository to publish, then
// waits until the site shows exactly those posts.
package site

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/cybernewt/herald/internal/module"
	"github.com/cybernewt/herald/internal/post"
)

const (
	secret   = "SITE_DISPATCH_TOKEN"
	attempts = 3
	maxIndex = 32 << 20 // The largest list of posts that is read, in bytes.
)

// Site is the module.
type Site struct {
	// DispatchURL is where GitHub takes events for the site's repository.
	DispatchURL string
	// IndexURL is the site's list of published posts.
	IndexURL string
	// Pause is the time between two looks at the site, or two tries at reaching GitHub.
	Pause time.Duration
	// Timeout is how long to wait for the posts to show.
	Timeout time.Duration
}

// New gives the module for the live site.
func New() *Site {
	return &Site{
		DispatchURL: "https://api.github.com/repos/cybernewt/site/dispatches",
		IndexURL:    post.SiteURL + "/posts.json",
		Pause:       10 * time.Second,
		Timeout:     12 * time.Minute, // The site gives a publish 10 minutes, then keeps old answers for one more.
	}
}

// Name implements module.Module.
func (*Site) Name() string { return "site" }

// Secrets implements module.Module. The token needs "Contents: write" on the site's repository, and nothing else.
func (*Site) Secrets() []string { return []string{secret} }

// Publish implements module.Publisher.
func (s *Site) Publish(ctx context.Context, snapshot post.Snapshot, tools module.Tools) error {
	if err := s.dispatch(ctx, snapshot.Commit, tools); err != nil {
		return fmt.Errorf("could not tell the site to publish: %w", err)
	}
	tools.Log("told the site to publish, waiting for the posts to show")
	return s.wait(ctx, snapshot, tools)
}

// dispatch sends the event that starts a publish. Sending it twice is harmless, so an outage is tried again.
func (s *Site) dispatch(ctx context.Context, commit string, tools module.Tools) error {
	event := map[string]any{"event_type": "posts-updated", "client_payload": map[string]string{"sha": commit}}
	var err error
	for attempt := range attempts {
		if attempt > 0 && !sleep(ctx, s.Pause) {
			break
		}
		_, err = tools.PostJSON(ctx, s.DispatchURL, tools.Secrets[secret], event)
		if err == nil || module.IsNotSent(err) {
			break
		}
	}
	return err
}

// wait returns once the site lists exactly the posts in the snapshot.
func (s *Site) wait(ctx context.Context, snapshot post.Snapshot, tools module.Tools) error {
	ctx, cancel := context.WithTimeout(ctx, s.Timeout)
	defer cancel()
	want := map[string]bool{}
	for _, p := range snapshot.Posts {
		want[p.Slug] = true
	}
	problem := errors.New("the site was not asked")
	for {
		live, err := s.live(ctx, tools)
		if err == nil {
			err = compare(want, live)
		}
		if err == nil {
			return nil
		}
		if ctx.Err() == nil { // Otherwise the error only says that time ran out.
			problem = err
		}
		if !sleep(ctx, s.Pause) {
			return fmt.Errorf("the posts are not live (%w): %w", ctx.Err(), problem)
		}
	}
}

// live gives the slugs of the posts the site lists.
func (s *Site) live(ctx context.Context, tools module.Tools) (map[string]bool, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, s.IndexURL, nil)
	if err != nil {
		return nil, err
	}
	request.Header.Set("User-Agent", "cybernewt-herald")
	response, err := tools.HTTP.Do(request)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("the site answered HTTP %d", response.StatusCode)
	}
	var index struct {
		Posts []struct {
			Slug string `json:"slug"`
		} `json:"posts"`
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, maxIndex)).Decode(&index); err != nil {
		return nil, fmt.Errorf("could not read the site's list of posts: %w", err)
	}
	slugs := map[string]bool{}
	for _, p := range index.Posts {
		slugs[p.Slug] = true
	}
	return slugs, nil
}

// compare gives an error that names every difference between the posts wanted and the posts live.
func compare(want, live map[string]bool) error {
	var differences []string
	for slug := range want {
		if !live[slug] {
			differences = append(differences, "missing "+slug)
		}
	}
	for slug := range live {
		if !want[slug] {
			differences = append(differences, fmt.Sprintf("still there %q", slug))
		}
	}
	if len(differences) == 0 {
		return nil
	}
	slices.Sort(differences)
	return errors.New(strings.Join(differences, ", "))
}

// sleep waits, and says whether it got to the end before ctx did.
func sleep(ctx context.Context, d time.Duration) bool {
	select {
	case <-ctx.Done():
		return false
	case <-time.After(d):
		return ctx.Err() == nil
	}
}
