package sent

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/cybernewt/herald/internal/git"
)

func run(t *testing.T, dir, stdin string, args ...string) string {
	t.Helper()
	out, err := git.Run(ctx, dir, stdin, args...)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// repositories makes an empty remote, and a function that makes local repositories using it.
func repositories(t *testing.T) (remote string, local func() *Branch) {
	t.Helper()
	remote = t.TempDir()
	run(t, remote, "", "init", "--quiet", "--bare")
	return remote, func() *Branch {
		dir := t.TempDir()
		run(t, dir, "", "init", "--quiet")
		run(t, dir, "", "remote", "add", "origin", remote)
		return &Branch{Dir: dir, Remote: "origin", Name: "state"}
	}
}

func TestBranchKeepsTheRecordOnTheRemote(t *testing.T) {
	t.Parallel()
	remote, local := repositories(t)
	first := local()
	if data, err := first.Load(ctx); data != nil || err != nil {
		t.Fatalf("a missing branch gave %q, error %v", data, err)
	}
	for _, text := range []string{"one\n", "two\n"} {
		if err := first.Save(ctx, []byte(text), "save "+text); err != nil {
			t.Fatal(err)
		}
	}
	second := local()
	if data, err := second.Load(ctx); string(data) != "two" || err != nil {
		t.Fatalf("got %q, error %v", data, err)
	}
	if err := second.Save(ctx, []byte("three\n"), "save three"); err != nil {
		t.Fatal(err)
	}
	if got := run(t, remote, "", "log", "--format=%s", "state"); got != "save three\nsave two\nsave one" {
		t.Errorf("got history %q", got)
	}
	if files, err := os.ReadDir(second.Dir); err != nil || len(files) != 1 { // Only .git.
		t.Errorf("the working folder was changed: %v", files)
	}
}

func TestBranchDoesNotOverwriteAnotherSave(t *testing.T) {
	t.Parallel()
	remote, local := repositories(t)
	one, two := local(), local()
	for _, branch := range []*Branch{one, two} {
		if _, err := branch.Load(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if err := one.Save(ctx, []byte("one"), "one"); err != nil {
		t.Fatal(err)
	}
	if err := two.Save(ctx, []byte("two"), "two"); err == nil {
		t.Error("the second save replaced the first")
	}
	if got := run(t, remote, "", "show", "state:"+FileName); got != "one" {
		t.Errorf("the remote holds %q", got)
	}
}

func TestBranchLoadFailuresAreNotAnEmptyRecord(t *testing.T) {
	t.Parallel()
	t.Run("no remote", func(t *testing.T) {
		t.Parallel()
		_, local := repositories(t)
		branch := local()
		branch.Remote = "elsewhere"
		if data, err := branch.Load(ctx); err == nil {
			t.Errorf("got %q and no error", data)
		}
	})
	t.Run("no file on the branch", func(t *testing.T) {
		t.Parallel()
		_, local := repositories(t)
		branch := local()
		tree := run(t, branch.Dir, "", "mktree")
		commit := run(t, branch.Dir, "", "-c", "user.name=t", "-c", "user.email=t@example.com", "commit-tree", tree, "-m", "empty")
		run(t, branch.Dir, "", "push", "--quiet", "origin", commit+":refs/heads/state")
		if data, err := branch.Load(ctx); err == nil || !strings.Contains(err.Error(), "has no sent.json") {
			t.Errorf("got %q, error %v", data, err)
		}
	})
	t.Run("commit missing on the remote", func(t *testing.T) {
		t.Parallel()
		remote, local := repositories(t)
		ref := filepath.Join(remote, "refs", "heads", "state")
		if err := os.WriteFile(ref, []byte(strings.Repeat("1", 40)+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if data, err := local().Load(ctx); err == nil {
			t.Errorf("got %q and no error", data)
		}
	})
}

func TestBranchSaveFailures(t *testing.T) {
	t.Parallel()
	_, local := repositories(t)
	noRepository := &Branch{Dir: t.TempDir(), Remote: "origin", Name: "state"}
	badName := local()
	badName.Name = "not a name"
	badParent := local()
	badParent.last = "nothing"
	for name, branch := range map[string]*Branch{"no repository": noRepository, "bad branch name": badName, "bad parent": badParent} {
		if err := branch.Save(ctx, []byte("text"), "message"); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}
