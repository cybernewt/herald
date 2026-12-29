// Command herald publishes the posts in a checkout of the posts repository, then announces the new ones.
//
//	herald -posts <folder> [-dry-run] [-repo <folder>]
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/cybernewt/herald/internal/herald"
	"github.com/cybernewt/herald/internal/module"
	"github.com/cybernewt/herald/internal/modules"
	"github.com/cybernewt/herald/internal/post"
	"github.com/cybernewt/herald/internal/sent"
)

var exit = os.Exit // The tests replace it.

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	exit(command{
		publishers: modules.Publishers(),
		announcers: modules.Announcers(),
		getenv:     os.Getenv,
		stdout:     os.Stdout,
		stderr:     os.Stderr,
	}.run(ctx, os.Args[1:]))
}

// command is herald with everything it uses from outside.
type command struct {
	publishers     []module.Publisher
	announcers     []module.Announcer
	getenv         func(string) string
	stdout, stderr io.Writer
}

// run gives the exit code: 0 for success, 1 for a failure, 2 for wrong arguments.
func (c command) run(ctx context.Context, args []string) int {
	flags := flag.NewFlagSet("herald", flag.ContinueOnError)
	flags.SetOutput(c.stderr)
	posts := flags.String("posts", "", "the `folder` with a checkout of the posts repository (required)")
	repo := flags.String("repo", ".", "the `folder` with a checkout of herald, whose \"state\" branch records what was announced")
	dryRun := flags.Bool("dry-run", false, "say what would happen, and do none of it")
	switch err := flags.Parse(args); {
	case errors.Is(err, flag.ErrHelp):
		return 0
	case err != nil:
		return 2
	case *posts == "" || flags.NArg() > 0:
		flags.Usage()
		return 2
	}

	if err := c.herald(ctx, *posts, *repo, *dryRun); err != nil {
		for line := range strings.Lines(err.Error()) {
			c.print(c.stderr, "error", line)
		}
		return 1
	}
	return 0
}

func (c command) herald(ctx context.Context, posts, repo string, dryRun bool) error {
	snapshot, err := post.Load(ctx, posts)
	if err != nil {
		return err
	}
	h := herald.Herald{
		Publishers: c.publishers,
		Announcers: c.announcers,
		Store:      &sent.Branch{Dir: repo, Remote: "origin", Name: "state"},
		HTTP:       &http.Client{Timeout: 30 * time.Second},
		Getenv:     c.getenv,
		Now:        time.Now,
		Log:        c.log,
		DryRun:     dryRun,
	}
	return h.Run(ctx, snapshot)
}

func (c command) log(format string, args ...any) {
	line := fmt.Sprintf(format, args...)
	if warning, ok := strings.CutPrefix(line, "warning: "); ok {
		c.print(c.stdout, "warning", warning)
		return
	}
	fmt.Fprintln(c.stdout, oneLine(line))
}

// print writes a warning or an error, which GitHub Actions then shows on the page of the run.
func (c command) print(w io.Writer, level, text string) {
	text = oneLine(text)
	if c.getenv("GITHUB_ACTIONS") == "true" {
		fmt.Fprintf(w, "::%s::%s\n", level, strings.ReplaceAll(text, "%", "%25"))
		return
	}
	fmt.Fprintf(w, "%s: %s\n", level, text)
}

// oneLine keeps text from outside on the line it was put on. GitHub Actions obeys lines that start with "::".
func oneLine(text string) string {
	return strings.Join(strings.FieldsFunc(text, func(r rune) bool { return r == '\n' || r == '\r' }), " ")
}
