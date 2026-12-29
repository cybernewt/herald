package sent

import (
	"context"
	"fmt"

	"github.com/cybernewt/herald/internal/git"
)

// FileName is the file on the branch that holds the record.
const FileName = "sent.json"

// Branch is a Store that keeps the record as one file on a branch of a git remote. Every save is pushed, and the
// checked-out files are never touched. If something else has changed the branch meanwhile, the save fails.
type Branch struct {
	// Dir is a local repository that has the remote.
	Dir string
	// Remote is the name of the remote, such as "origin".
	Remote string
	// Name is the name of the branch. The first save makes it.
	Name string

	last string // The commit the next save builds on, or empty for a new branch.
}

// Load implements Store.
func (b *Branch) Load(ctx context.Context) ([]byte, error) {
	b.last = ""
	_, err := git.Run(ctx, b.Dir, "", "ls-remote", "--exit-code", "--heads", b.Remote, b.ref())
	if git.ExitCode(err) == 2 { // How ls-remote says that it reached the remote and the branch is not there.
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if _, err := git.Run(ctx, b.Dir, "", "fetch", "--quiet", "--no-tags", b.Remote, b.ref()); err != nil {
		return nil, err
	}
	text, err := git.Run(ctx, b.Dir, "", "show", "FETCH_HEAD:"+FileName)
	if err != nil {
		return nil, fmt.Errorf("the branch %s has no %s: %w", b.Name, FileName, err)
	}
	b.last, err = git.Run(ctx, b.Dir, "", "rev-parse", "FETCH_HEAD")
	return []byte(text), err
}

// Save implements Store.
func (b *Branch) Save(ctx context.Context, data []byte, message string) error {
	var err error
	run := func(stdin string, args ...string) string { // Does nothing once a command has failed.
		if err != nil {
			return ""
		}
		var out string
		out, err = git.Run(ctx, b.Dir, stdin, args...)
		return out
	}
	blob := run(string(data), "hash-object", "-w", "--stdin")
	tree := run(fmt.Sprintf("100644 blob %s\t%s\n", blob, FileName), "mktree")
	args := []string{
		"-c", "user.name=github-actions[bot]",
		"-c", "user.email=41898282+github-actions[bot]@users.noreply.github.com",
		"commit-tree", tree, "-m", message,
	}
	if b.last != "" {
		args = append(args, "-p", b.last)
	}
	commit := run("", args...)
	run("", "push", "--quiet", b.Remote, commit+":"+b.ref())
	if err == nil {
		b.last = commit
	}
	return err
}

func (b *Branch) ref() string { return "refs/heads/" + b.Name }
