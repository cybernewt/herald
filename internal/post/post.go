// Package post reads posts from a checkout of the posts repository.
package post

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"

	"go.yaml.in/yaml/v3"

	"github.com/cybernewt/herald/internal/git"
)

// SiteURL is the address of the site the posts are published on.
const SiteURL = "https://cybernewt.net"

// Post is one published post. Its text comes from outside, so treat it as untrusted.
type Post struct {
	// Slug is the name of the post's folder, and the last part of its address.
	Slug string
	// URL is the full address of the post on the site.
	URL string
	// Title is one line of plain text.
	Title string
	// Summary is one or two sentences of plain text, on one line.
	Summary string
	// Tags are lowercase words joined by hyphens.
	Tags []string
	// Published is when the post was made, in UTC. It is midnight for a post that gives only a date.
	Published time.Time
	// Body is the markdown, without the metadata at the top of the file.
	Body string
}

// Snapshot is every published post at one commit of the posts repository.
type Snapshot struct {
	// Commit is the full commit id.
	Commit string
	// Posts holds the posts, oldest first. Drafts are left out.
	Posts []Post
}

var (
	slugPattern = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)
	fence       = regexp.MustCompile(`^\x{FEFF}?---[ \t]*\r?\n((?s:.*?)\r?\n)??---[ \t]*(?:\r?\n|$)`)
)

// Load reads dir, the root of a checkout of the posts repository. One unreadable post fails the whole load, as it
// does on the site, and the error names every such post.
func Load(ctx context.Context, dir string) (Snapshot, error) {
	commit, err := head(ctx, dir)
	if err != nil {
		return Snapshot{}, err
	}
	content := filepath.Join(dir, "content")
	folders, err := os.ReadDir(content)
	if err != nil {
		return Snapshot{}, fmt.Errorf("could not read the posts: %w", err)
	}

	snapshot := Snapshot{Commit: commit}
	var problems []error
	for _, folder := range folders {
		file := filepath.Join(content, folder.Name(), "index.md")
		// Lstat, not Stat: a link could point at a file outside the posts repository.
		info, err := os.Lstat(file)
		if err != nil {
			continue // Not a post: the site skips anything without an index.md too.
		}
		if !folder.IsDir() || !info.Mode().IsRegular() {
			problems = append(problems, fmt.Errorf("%q: not a plain folder and file", folder.Name()))
			continue
		}
		var post Post
		var draft bool
		text, err := os.ReadFile(file)
		if err == nil {
			post, draft, err = Parse(folder.Name(), string(text))
		}
		switch {
		case err != nil:
			problems = append(problems, fmt.Errorf("%q: %w", folder.Name(), err))
		case !draft:
			snapshot.Posts = append(snapshot.Posts, post)
		}
	}
	if len(problems) > 0 {
		return Snapshot{}, errors.Join(problems...)
	}
	if len(snapshot.Posts) == 0 {
		return Snapshot{}, fmt.Errorf("there are no published posts in %s", content)
	}
	slices.SortFunc(snapshot.Posts, func(a, b Post) int {
		if order := a.Published.Compare(b.Published); order != 0 {
			return order
		}
		return strings.Compare(a.Slug, b.Slug)
	})
	return snapshot, nil
}

// head is the commit checked out in dir, which must be the root of a repository. Without that check, a plain folder
// inside another repository would give that repository's commit.
func head(ctx context.Context, dir string) (string, error) {
	prefix, err := git.Run(ctx, dir, "", "rev-parse", "--show-prefix")
	if err != nil {
		return "", fmt.Errorf("%s is not a checkout of the posts repository: %w", dir, err)
	}
	if prefix != "" {
		return "", fmt.Errorf("%s is not the root of a checkout of the posts repository", dir)
	}
	return git.Run(ctx, dir, "", "rev-parse", "--verify", "HEAD")
}

// Parse reads the text of one post's index.md, and says whether it is a draft.
//
// It checks the form of what modules rely on. Lengths and unknown fields are left to the posts repository's own
// checks, so that loosening a rule there does not stop publishing here.
func Parse(slug, text string) (post Post, draft bool, err error) {
	if !slugPattern.MatchString(slug) {
		return Post{}, false, errors.New("the folder name must be lowercase words joined by hyphens")
	}
	match := fence.FindStringSubmatchIndex(text)
	if match == nil {
		return Post{}, false, errors.New("there is no metadata block at the top")
	}
	var meta struct {
		Title   string   `yaml:"title"`
		Date    string   `yaml:"date"`
		Time    string   `yaml:"time"`
		Summary string   `yaml:"summary"`
		Tags    []string `yaml:"tags"`
		Draft   bool     `yaml:"draft"`
	}
	if match[2] >= 0 {
		if err := yaml.Unmarshal([]byte(text[match[2]:match[3]]), &meta); err != nil {
			return Post{}, false, fmt.Errorf("could not read the metadata: %w", err)
		}
	}
	title, summary := strings.TrimSpace(meta.Title), strings.TrimSpace(meta.Summary)
	if !isLine(title) {
		return Post{}, false, errors.New("title must be one line of text")
	}
	if !isLine(summary) {
		return Post{}, false, errors.New("summary must be one line of text")
	}
	for _, tag := range meta.Tags {
		if !slugPattern.MatchString(tag) {
			return Post{}, false, fmt.Errorf("tag %q must be lowercase words joined by hyphens", tag)
		}
	}
	published, err := parseTime(meta.Date, meta.Time)
	if err != nil {
		return Post{}, false, err
	}
	return Post{
		Slug:      slug,
		URL:       SiteURL + "/blog/" + slug,
		Title:     title,
		Summary:   summary,
		Tags:      meta.Tags,
		Published: published,
		Body:      strings.TrimSpace(text[match[1]:]),
	}, meta.Draft, nil
}

func parseTime(date, clock string) (time.Time, error) {
	if clock == "" {
		clock = "00:00"
	}
	published, err := time.Parse("2006-01-02 15:04", date+" "+clock)
	if err != nil {
		return time.Time{}, fmt.Errorf("date %q and time %q must be YYYY-MM-DD and HH:MM", date, clock)
	}
	return published, nil
}

// isLine says whether text is a line that can be shown: not empty, with no line breaks or control characters.
func isLine(text string) bool {
	return text != "" && !strings.ContainsFunc(text, func(r rune) bool {
		return unicode.IsControl(r) || r == '\u2028' || r == '\u2029'
	})
}
