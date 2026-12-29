// Package template is the starting point for a module that announces posts somewhere. It works, but herald never runs
// it: only the modules listed in internal/modules/modules.go run.
//
// To make a module, copy this folder and follow "Adding a module" in the README.
package template

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/cybernewt/herald/internal/module"
	"github.com/cybernewt/herald/internal/post"
)

// TODO: rename this, and set the secret with the same name on the herald repository and in herald.yml.
const secret = "TEMPLATE_TOKEN"

// Template is the module.
type Template struct {
	// Endpoint is where announcements are sent. The tests point it at a fake.
	Endpoint string
}

// New gives the module as herald runs it.
func New() *Template {
	return &Template{Endpoint: "https://api.example.com/announcements"} // TODO: the real address.
}

// Name implements module.Module. TODO: choose it with care: changing it later announces the posts again.
func (*Template) Name() string { return "template" }

// Secrets implements module.Module.
func (*Template) Secrets() []string { return []string{secret} }

// Since implements module.Announcer. TODO: the day you switch the module on. Older posts are never announced.
func (*Template) Since() time.Time { return time.Date(2026, time.December, 29, 0, 0, 0, 0, time.UTC) }

// Announce implements module.Announcer.
func (t *Template) Announce(ctx context.Context, p post.Post, tools module.Tools) (string, error) {
	// PostJSON already marks errors that mean "certainly not sent", which herald tries again on the next run.
	answer, err := tools.PostJSON(ctx, t.Endpoint, tools.Secrets[secret], map[string]string{"text": message(p)})
	if err != nil {
		return "", err
	}
	// From here on it has been sent, so an error must not be marked as NotSent.
	var created struct {
		URL string `json:"url"`
	}
	if err := json.Unmarshal(answer, &created); err != nil {
		return "", fmt.Errorf("could not read the answer: %w", err)
	}
	if created.URL == "" {
		return "", errors.New("the answer has no address")
	}
	return created.URL, nil
}

// message is the text of the announcement. TODO: write it for the place it goes to, within its length limit.
func message(p post.Post) string {
	return fmt.Sprintf("%s\n\n%s\n\n%s", p.Title, p.Summary, p.URL)
}
