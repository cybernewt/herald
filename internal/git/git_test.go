package git

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestRunReturnsOutputWithoutTheLastLineEnding(t *testing.T) {
	dir := t.TempDir()
	if _, err := Run(context.Background(), dir, "", "init", "--quiet"); err != nil {
		t.Fatal(err)
	}
	// The id git gives an object that holds "hello\n".
	got, err := Run(context.Background(), dir, "hello\n", "hash-object", "--stdin")
	if err != nil {
		t.Fatal(err)
	}
	if want := "ce013625030ba8dba906f756967f9e9ca394464a"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestRunExplainsAFailure(t *testing.T) {
	_, err := Run(context.Background(), t.TempDir(), "", "not-a-command")
	if err == nil {
		t.Fatal("no error")
	}
	if !strings.Contains(err.Error(), "git not-a-command") || !strings.Contains(err.Error(), "is not a git command") {
		t.Errorf("unhelpful error: %v", err)
	}
	if code := ExitCode(err); code != 1 {
		t.Errorf("exit code %d, want 1", code)
	}
}

func TestExitCodeOfAnotherError(t *testing.T) {
	if code := ExitCode(errors.New("no git")); code != -1 {
		t.Errorf("got %d, want -1", code)
	}
}
