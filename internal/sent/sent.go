// Package sent keeps the record of which module has announced which post, so that nothing is announced twice.
package sent

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"time"
)

// Status says how far an announcement got.
type Status string

const (
	// Sending is recorded just before a module is called. An entry that still says so afterwards means the call did
	// not come to a clear end, and nobody knows whether the announcement went out.
	Sending Status = "sending"
	// Sent is recorded once a module says the announcement is out.
	Sent Status = "sent"
)

// Entry is what is known about one post and one module.
type Entry struct {
	Status Status `json:"status"`
	// At is when the status was recorded.
	At time.Time `json:"at"`
	// URL is the address of the announcement, if the module gave one.
	URL string `json:"url,omitempty"`
}

// Store keeps the text of the record between runs.
type Store interface {
	// Load gives the text saved last, or nil if nothing has been saved yet. Anything else that goes wrong must be an
	// error: taking an unreadable record for an empty one would announce everything again.
	Load(ctx context.Context) ([]byte, error)
	// Save replaces the text. It returns only once the text is safely kept. The message says what changed.
	Save(ctx context.Context, data []byte, message string) error
}

// Record is the record of announcements. Every change is saved straight away.
type Record struct {
	store   Store
	entries map[string]map[string]Entry // By module, then slug.
}

const version = 1

type file struct {
	Version int                         `json:"version"`
	Modules map[string]map[string]Entry `json:"modules"`
}

// Open reads the record from store.
func Open(ctx context.Context, store Store) (*Record, error) {
	data, err := store.Load(ctx)
	if err != nil {
		return nil, fmt.Errorf("could not load the record of announcements: %w", err)
	}
	record := &Record{store: store, entries: map[string]map[string]Entry{}}
	if data == nil {
		return record, nil
	}
	var saved file
	if err := json.Unmarshal(data, &saved); err != nil {
		return nil, fmt.Errorf("could not read the record of announcements: %w", err)
	}
	if saved.Version != version {
		return nil, fmt.Errorf("the record of announcements has version %d, not %d", saved.Version, version)
	}
	for module, posts := range saved.Modules {
		for slug, entry := range posts {
			if entry.Status != Sending && entry.Status != Sent {
				return nil, fmt.Errorf("the record of announcements has an unknown status %q for %s, %s", entry.Status, module, slug)
			}
		}
		record.entries[module] = posts
	}
	return record, nil
}

// Get gives the entry for a module and post, if there is one.
func (r *Record) Get(module, slug string) (Entry, bool) {
	entry, ok := r.entries[module][slug]
	return entry, ok
}

// Set records entry for a module and post, and saves the record. If it cannot be saved, nothing changes.
func (r *Record) Set(ctx context.Context, module, slug string, entry Entry) error {
	posts := maps.Clone(r.entries[module])
	if posts == nil {
		posts = map[string]Entry{}
	}
	posts[slug] = entry
	return r.save(ctx, module, posts, fmt.Sprintf("%s: %s %s", module, entry.Status, slug))
}

// Remove forgets a module and post, and saves the record. If it cannot be saved, nothing changes.
func (r *Record) Remove(ctx context.Context, module, slug string) error {
	posts := maps.Clone(r.entries[module])
	delete(posts, slug)
	return r.save(ctx, module, posts, fmt.Sprintf("%s: not sent %s", module, slug))
}

func (r *Record) save(ctx context.Context, module string, posts map[string]Entry, message string) error {
	entries := maps.Clone(r.entries)
	entries[module] = posts
	// These types always turn into JSON, so there is no error to handle.
	data, _ := json.MarshalIndent(file{Version: version, Modules: entries}, "", "  ")
	if err := r.store.Save(ctx, append(data, '\n'), message); err != nil {
		return fmt.Errorf("could not save the record of announcements: %w", err)
	}
	r.entries = entries
	return nil
}
