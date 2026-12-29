package sent

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

type memory struct {
	data     []byte
	messages []string
	err      error
}

func (m *memory) Load(context.Context) ([]byte, error) { return m.data, m.err }

func (m *memory) Save(_ context.Context, data []byte, message string) error {
	if m.err != nil {
		return m.err
	}
	m.data, m.messages = data, append(m.messages, message)
	return nil
}

var (
	ctx = context.Background()
	now = time.Date(2026, 12, 29, 13, 32, 0, 0, time.UTC)
)

func open(t *testing.T, store Store) *Record {
	t.Helper()
	record, err := Open(ctx, store)
	if err != nil {
		t.Fatal(err)
	}
	return record
}

func TestRecordIsKeptBetweenRuns(t *testing.T) {
	store := &memory{}
	record := open(t, store)
	if _, ok := record.Get("a", "one"); ok {
		t.Error("a new record is not empty")
	}
	entry := Entry{Status: Sent, At: now, URL: "https://example.com/1"}
	for _, change := range []error{
		record.Set(ctx, "a", "one", entry),
		record.Set(ctx, "a", "two", Entry{Status: Sending, At: now}),
		record.Set(ctx, "b", "one", Entry{Status: Sending, At: now}),
		record.Remove(ctx, "a", "two"),
	} {
		if change != nil {
			t.Fatal(change)
		}
	}

	again := open(t, store)
	if got, ok := again.Get("a", "one"); !ok || got != entry {
		t.Errorf("got %+v, want %+v", got, entry)
	}
	if _, ok := again.Get("a", "two"); ok {
		t.Error("a removed entry came back")
	}
	if got, _ := again.Get("b", "one"); got.Status != Sending {
		t.Errorf("got %+v", got)
	}
	if got, want := strings.Join(store.messages, "; "), "a: sent one; a: sending two; b: sending one; a: not sent two"; got != want {
		t.Errorf("got messages %q, want %q", got, want)
	}
}

func TestAChangeThatIsNotSavedIsNotMade(t *testing.T) {
	store := &memory{}
	record := open(t, store)
	if err := record.Set(ctx, "a", "one", Entry{Status: Sending, At: now}); err != nil {
		t.Fatal(err)
	}
	store.err = errors.New("offline")
	if err := record.Set(ctx, "a", "two", Entry{Status: Sending, At: now}); !errors.Is(err, store.err) {
		t.Errorf("got error %v", err)
	}
	if err := record.Remove(ctx, "a", "one"); !errors.Is(err, store.err) {
		t.Errorf("got error %v", err)
	}
	if _, ok := record.Get("a", "two"); ok {
		t.Error("the unsaved entry is there")
	}
	if _, ok := record.Get("a", "one"); !ok {
		t.Error("the entry whose removal was not saved is gone")
	}
}

func TestOpenRefusesARecordItCannotTrust(t *testing.T) {
	for name, test := range map[string]struct {
		store *memory
		want  string
	}{
		"not loaded":     {&memory{err: errors.New("offline")}, "offline"},
		"empty file":     {&memory{data: []byte{}}, "could not read"},
		"not JSON":       {&memory{data: []byte("oops")}, "could not read"},
		"later version":  {&memory{data: []byte(`{"version":2}`)}, "version 2"},
		"unknown status": {&memory{data: []byte(`{"version":1,"modules":{"a":{"one":{"status":"Sent"}}}}`)}, `"Sent"`},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := Open(ctx, test.store); err == nil || !strings.Contains(err.Error(), test.want) {
				t.Errorf("got error %v, want one with %q", err, test.want)
			}
		})
	}
}
