package modules

import (
	"context"
	"testing"

	"github.com/cybernewt/herald/internal/herald"
	"github.com/cybernewt/herald/internal/module"
	"github.com/cybernewt/herald/internal/modules/template"
	"github.com/cybernewt/herald/internal/post"
)

var _ module.Announcer = template.New() // The template must stay a working module.

type empty struct{}

func (empty) Load(context.Context) ([]byte, error)       { return nil, nil }
func (empty) Save(context.Context, []byte, string) error { panic("a dry run saved the record") }

// Herald checks the setup before it runs anything, so a dry run finds clashing names and missing start dates.
func TestTheModulesAreSetUpCorrectly(t *testing.T) {
	h := &herald.Herald{
		Publishers: Publishers(),
		Announcers: Announcers(),
		Store:      empty{},
		Getenv:     func(string) string { return "" },
		Log:        t.Logf,
		DryRun:     true,
	}
	if err := h.Run(context.Background(), post.Snapshot{}); err != nil {
		t.Error(err)
	}
}

func TestTheSiteIsPublishedAndTheTemplateIsNotRun(t *testing.T) {
	if all := Publishers(); len(all) == 0 || all[0].Name() != "site" {
		t.Errorf("the site is not published first: %v", all)
	}
	for _, announcer := range Announcers() {
		if announcer.Name() == template.New().Name() {
			t.Error("the template is in use, or a copy of it still has its name")
		}
	}
}
