package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/cybernewt/herald/internal/git"
	"github.com/cybernewt/herald/internal/module"
	"github.com/cybernewt/herald/internal/post"
)

// fake is a module of either kind.
type fake struct {
	name string
	err  error
	got  []string
}

func (f *fake) Name() string    { return f.name }
func (*fake) Secrets() []string { return nil }
func (*fake) Since() time.Time  { return time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC) }

func (f *fake) Publish(_ context.Context, snapshot post.Snapshot, tools module.Tools) error {
	tools.Log("a line\n::error::from outside")
	f.got = append(f.got, snapshot.Commit)
	return f.err
}

func (f *fake) Announce(_ context.Context, p post.Post, _ module.Tools) (string, error) {
	f.got = append(f.got, p.Slug)
	return "", f.err
}

func run(t *testing.T, dir string, args ...string) {
	t.Helper()
	if _, err := git.Run(context.Background(), dir, "", args...); err != nil {
		t.Fatal(err)
	}
}

// repositories makes a posts repository with one post, and a herald repository with an empty remote.
func repositories(t *testing.T) (posts, repo string) {
	t.Helper()
	posts, repo = t.TempDir(), t.TempDir()
	remote := t.TempDir()
	folder := filepath.Join(posts, "content", "a-post")
	if err := os.MkdirAll(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	text := "---\ntitle: A post\ndate: 2026-12-29\nsummary: What it says.\ntags: [vpn]\n---\nBody.\n"
	if err := os.WriteFile(filepath.Join(folder, "index.md"), []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	run(t, posts, "init", "--quiet")
	run(t, posts, "add", ".")
	run(t, posts, "-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false", "commit", "--quiet", "-m", "post")
	run(t, remote, "init", "--quiet", "--bare")
	run(t, repo, "init", "--quiet")
	run(t, repo, "remote", "add", "origin", remote)
	return posts, repo
}

// start runs the command and returns its exit code and output.
func start(c command, actions string, args ...string) (code int, stdout, stderr string) {
	var out, errs bytes.Buffer
	c.stdout, c.stderr = &out, &errs
	c.getenv = func(name string) string { return map[string]string{"GITHUB_ACTIONS": actions}[name] }
	code = c.run(context.Background(), args)
	return code, out.String(), errs.String()
}

func TestAPostIsPublishedAndAnnouncedOnce(t *testing.T) {
	t.Parallel()
	posts, repo := repositories(t)
	site, news := &fake{name: "site"}, &fake{name: "news"}
	c := command{publishers: []module.Publisher{site}, announcers: []module.Announcer{news}}

	code, stdout, stderr := start(c, "", "-posts", posts, "-repo", repo, "-dry-run")
	if code != 0 || len(site.got)+len(news.got) != 0 || !strings.Contains(stdout, "news: would announce a-post") {
		t.Errorf("dry run: exit code %d, called %v %v\n%s%s", code, site.got, news.got, stdout, stderr)
	}
	for range 2 {
		if code, stdout, stderr = start(c, "", "-posts", posts, "-repo", repo); code != 0 {
			t.Fatalf("exit code %d\n%s%s", code, stdout, stderr)
		}
	}
	if len(site.got) != 2 || len(news.got) != 1 || news.got[0] != "a-post" {
		t.Errorf("published %v, announced %v", site.got, news.got)
	}
	if !strings.Contains(stdout, "site: a line ::error::from outside\n") {
		t.Errorf("a line from outside was not kept on its line:\n%s", stdout)
	}
}

func TestFailuresAndWarningsAreShownInGitHubActions(t *testing.T) {
	t.Parallel()
	posts, repo := repositories(t)
	news := &fake{name: "news", err: errors.New("100% broken\r\n::set-output::x")}
	c := command{announcers: []module.Announcer{news}}

	code, _, stderr := start(c, "true", "-posts", posts, "-repo", repo)
	if code != 1 || !strings.Contains(stderr, "::error::news: a-post: ") || !strings.Contains(stderr, "100%25 broken") {
		t.Errorf("exit code %d\n%s", code, stderr)
	}
	for line := range strings.Lines(stderr) {
		if !strings.HasPrefix(line, "::error::") {
			t.Errorf("a line from outside could be obeyed: %q", line)
		}
	}
	code, stdout, _ := start(c, "true", "-posts", posts, "-repo", repo)
	if code != 0 || !strings.Contains(stdout, "\n::warning::news: a-post may or may not") {
		t.Errorf("exit code %d\n%s", code, stdout)
	}
	if _, stdout, _ = start(c, "", "-posts", posts, "-repo", repo); !strings.Contains(stdout, "\nwarning: news: a-post") {
		t.Errorf("no plain warning:\n%s", stdout)
	}
}

func TestArguments(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct {
		args []string
		code int
		want string
	}{
		"help":         {[]string{"-help"}, 0, "Usage of herald"},
		"no folder":    {nil, 2, "Usage of herald"},
		"unknown":      {[]string{"-nope"}, 2, "not defined: -nope"},
		"extra":        {[]string{"-posts", "a", "b"}, 2, "Usage of herald"},
		"wrong folder": {[]string{"-posts", filepath.Join(t.TempDir(), "none")}, 1, "error: "},
	} {
		code, _, stderr := start(command{}, "", test.args...)
		if code != test.code || !strings.Contains(stderr, test.want) {
			t.Errorf("%s: exit code %d, want %d\n%s", name, code, test.code, stderr)
		}
	}
}

func TestMainPassesOnTheExitCode(t *testing.T) {
	code := -1
	args := os.Args
	exit = func(c int) { code = c }
	defer func() { os.Args, exit = args, os.Exit }()
	os.Args = []string{"herald", "-help"}
	main()
	if code != 0 {
		t.Errorf("exit code %d, want 0", code)
	}
}
