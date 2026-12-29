package post

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/cybernewt/herald/internal/git"
)

const valid = `---
title: 'Example Corp: login flaw fixed'
date: 2026-12-29
time: 13:32
summary: A flaw let attackers skip the login page.
tags: [vpn, patch-management]
unknown: kept out of the way
---

The body.

---

After a rule.
`

func TestParse(t *testing.T) {
	want := Post{
		Slug:      "login-flaw",
		URL:       "https://cybernewt.net/blog/login-flaw",
		Title:     "Example Corp: login flaw fixed",
		Summary:   "A flaw let attackers skip the login page.",
		Tags:      []string{"vpn", "patch-management"},
		Published: time.Date(2026, 12, 29, 13, 32, 0, 0, time.UTC),
		Body:      "The body.\n\n---\n\nAfter a rule.",
	}
	for name, text := range map[string]string{
		"as written":   valid,
		"quoted dates": strings.NewReplacer("2026-12-29", "'2026-12-29'", "13:32", "'13:32'").Replace(valid),
		"byte order":   "\uFEFF" + valid,
	} {
		t.Run(name, func(t *testing.T) {
			got, draft, err := Parse("login-flaw", text)
			if err != nil || draft {
				t.Fatalf("draft %v, error %v", draft, err)
			}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("got  %+v\nwant %+v", got, want)
			}
		})
	}
}

func TestParseWindowsLineEndings(t *testing.T) {
	got, _, err := Parse("login-flaw", strings.ReplaceAll(valid, "\n", "\r\n"))
	if err != nil {
		t.Fatal(err)
	}
	if got.Title != "Example Corp: login flaw fixed" || !strings.HasPrefix(got.Body, "The body.") {
		t.Errorf("got %+v", got)
	}
}

func TestParseWithoutATimeIsMidnight(t *testing.T) {
	got, _, err := Parse("login-flaw", strings.Replace(valid, "time: 13:32\n", "", 1))
	if err != nil {
		t.Fatal(err)
	}
	if want := time.Date(2026, 12, 29, 0, 0, 0, 0, time.UTC); !got.Published.Equal(want) {
		t.Errorf("got %v, want %v", got.Published, want)
	}
}

func TestParseDraft(t *testing.T) {
	_, draft, err := Parse("login-flaw", strings.Replace(valid, "unknown: kept out of the way", "draft: true", 1))
	if err != nil || !draft {
		t.Errorf("draft %v, error %v", draft, err)
	}
}

func TestParseRefuses(t *testing.T) {
	for name, test := range map[string]struct{ slug, old, new, want string }{
		"a path as slug":       {slug: "../login", want: "folder name"},
		"an uppercase slug":    {slug: "Login", want: "folder name"},
		"no metadata":          {old: valid, new: "Only a body.", want: "no metadata"},
		"an empty block":       {old: valid, new: "---\n---\nBody.", want: "title"},
		"broken YAML":          {old: "tags: [", new: "tags: [[", want: "could not read"},
		"no title":             {old: "title:", new: "titel:", want: "title"},
		"a title on two lines": {old: "'Example Corp: login flaw fixed'", new: `"a\n::error::b"`, want: "title"},
		"a hidden line break":  {old: "'Example Corp: login flaw fixed'", new: `"a\u2028b"`, want: "title"},
		"no summary":           {old: "summary:", new: "sumary:", want: "summary"},
		"a tag with spaces":    {old: "vpn", new: "a vpn", want: `tag "a vpn"`},
		"no date":              {old: "date:", new: "dat:", want: "YYYY-MM-DD"},
		"a day that is not":    {old: "2026-12-29", new: "2026-02-30", want: "YYYY-MM-DD"},
		"a time that is not":   {old: "13:32", new: "25:00", want: "HH:MM"},
	} {
		t.Run(name, func(t *testing.T) {
			slug := test.slug
			if slug == "" {
				slug = "login-flaw"
			}
			_, _, err := Parse(slug, strings.Replace(valid, test.old, test.new, 1))
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Errorf("got error %v, want one with %q", err, test.want)
			}
		})
	}
}

// checkout makes a posts repository holding files, commits it and returns its folder and commit.
func checkout(t *testing.T, files map[string]string) (dir, commit string) {
	t.Helper()
	dir = t.TempDir()
	for name, text := range files {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, args := range [][]string{
		{"init", "--quiet"},
		{"add", "."},
		{"-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false", "commit", "--quiet", "--allow-empty", "-m", "posts"},
	} {
		if _, err := git.Run(context.Background(), dir, "", args...); err != nil {
			t.Fatal(err)
		}
	}
	commit, err := git.Run(context.Background(), dir, "", "rev-parse", "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	return dir, commit
}

func TestLoadGivesPublishedPostsOldestFirst(t *testing.T) {
	t.Parallel()
	older := strings.Replace(valid, "2026-12-29", "2026-12-01", 1)
	dir, commit := checkout(t, map[string]string{
		"content/b-same-time/index.md": valid,
		"content/a-same-time/index.md": valid,
		"content/z-oldest/index.md":    older,
		"content/a-draft/index.md":     strings.Replace(valid, "unknown: kept out of the way", "draft: true", 1),
		"content/no-post/notes.txt":    "not a post",
		"content/README.md":            "not a post either",
	})
	snapshot, err := Load(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	var slugs []string
	for _, post := range snapshot.Posts {
		slugs = append(slugs, post.Slug)
	}
	if want := []string{"z-oldest", "a-same-time", "b-same-time"}; !reflect.DeepEqual(slugs, want) {
		t.Errorf("got %v, want %v", slugs, want)
	}
	if snapshot.Commit != commit {
		t.Errorf("got commit %s, want %s", snapshot.Commit, commit)
	}
}

func TestLoadNamesEveryBadPost(t *testing.T) {
	t.Parallel()
	dir, _ := checkout(t, map[string]string{
		"content/good/index.md":               valid,
		"content/bad-one/index.md":            "nothing",
		"content/bad-two/index.md":            "nothing",
		"content/a-folder/index.md/notes.txt": "index.md is a folder here",
	})
	_, err := Load(context.Background(), dir)
	if err == nil {
		t.Fatal("no error")
	}
	for _, slug := range []string{"bad-one", "bad-two", "a-folder"} {
		if !strings.Contains(err.Error(), slug) {
			t.Errorf("%s is not named in: %v", slug, err)
		}
	}
}

func TestLoadRefusesLinks(t *testing.T) {
	t.Parallel()
	dir, _ := checkout(t, map[string]string{"content/good/index.md": valid, "secret.md": valid})
	if err := os.Mkdir(filepath.Join(dir, "content", "linked"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(dir, "secret.md"), filepath.Join(dir, "content", "linked", "index.md")); err != nil {
		t.Skipf("links cannot be made here: %v", err)
	}
	if _, err := Load(context.Background(), dir); err == nil || !strings.Contains(err.Error(), "linked") {
		t.Errorf("got error %v", err)
	}
}

func TestLoadRefusesAFolderThatIsNotThePostsRepository(t *testing.T) {
	t.Parallel()
	inside, _ := checkout(t, map[string]string{"content/good/index.md": valid})
	noContent, _ := checkout(t, nil)
	onlyDrafts, _ := checkout(t, map[string]string{"content/a/index.md": "---\ntitle: A\nsummary: B\ndate: 2026-01-01\ndraft: true\n---\n"})
	noCommit := t.TempDir()
	if _, err := git.Run(context.Background(), noCommit, "", "init", "--quiet"); err != nil {
		t.Fatal(err)
	}
	for name, test := range map[string]struct{ dir, want string }{
		"missing":             {filepath.Join(t.TempDir(), "none"), "not a checkout"},
		"inside a repository": {filepath.Join(inside, "content"), "not the root"},
		"no commit":           {noCommit, "rev-parse"},
		"no content":          {noContent, "could not read the posts"},
		"only drafts":         {onlyDrafts, "no published posts"},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := Load(context.Background(), test.dir); err == nil || !strings.Contains(err.Error(), test.want) {
				t.Errorf("got error %v, want one with %q", err, test.want)
			}
		})
	}
}
