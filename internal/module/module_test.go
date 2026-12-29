package module

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestNotSent(t *testing.T) {
	cause := errors.New("refused")
	err := fmt.Errorf("example: %w", NotSent(cause))
	if !IsNotSent(err) || !errors.Is(err, cause) || err.Error() != "example: refused" {
		t.Errorf("the mark or the cause was lost: %v", err)
	}
	if IsNotSent(cause) || IsNotSent(nil) {
		t.Error("an unmarked error counts as not sent")
	}
}

func TestPostJSON(t *testing.T) {
	var headers http.Header
	var body string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		headers, body = r.Header, r.Method+" "+string(data)
		fmt.Fprint(w, "done")
	}))
	defer server.Close()
	tools := Tools{HTTP: server.Client()}

	answer, err := tools.PostJSON(context.Background(), server.URL, "abc", map[string]string{"a": "b"})
	if err != nil || string(answer) != "done" {
		t.Fatalf("got %q, error %v", answer, err)
	}
	if body != `POST {"a":"b"}` {
		t.Errorf("sent %s", body)
	}
	if got := headers.Get("Authorization"); got != "Bearer abc" {
		t.Errorf("sent authorization %q", got)
	}
	if got := headers.Get("Content-Type"); got != "application/json" {
		t.Errorf("sent content type %q", got)
	}

	if _, err := tools.PostJSON(context.Background(), server.URL, "", nil); err != nil {
		t.Fatal(err)
	}
	if got, ok := headers["Authorization"]; ok {
		t.Errorf("sent authorization %q without a token", got)
	}
}

func TestPostJSONFailures(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/refused":
			http.Error(w, strings.Repeat("no ", 1000), http.StatusForbidden)
		case "/broken":
			http.Error(w, "oops", http.StatusBadGateway)
		case "/cut":
			w.Header().Set("Content-Length", "100")
			fmt.Fprint(w, "short")
		}
	}))
	defer server.Close()
	closed := httptest.NewServer(nil)
	closed.Close()

	for name, test := range map[string]struct {
		url     string
		body    any
		code    int
		notSent bool
	}{
		"cannot be JSON": {url: server.URL, body: func() {}, notSent: true},
		"bad address":    {url: "://", notSent: true},
		"refused":        {url: server.URL + "/refused", code: 403, notSent: true},
		"server error":   {url: server.URL + "/broken", code: 502},
		"cut off":        {url: server.URL + "/cut"},
		"no connection":  {url: closed.URL},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := Tools{HTTP: http.DefaultClient}.PostJSON(context.Background(), test.url, "secret-token", test.body)
			if err == nil {
				t.Fatal("no error")
			}
			if IsNotSent(err) != test.notSent {
				t.Errorf("not sent is %v for: %v", !test.notSent, err)
			}
			var status *StatusError
			if errors.As(err, &status) != (test.code != 0) || (status != nil && status.Code != test.code) {
				t.Errorf("got %v, want status %d", err, test.code)
			}
			if len(err.Error()) > 400 || strings.Contains(err.Error(), "secret-token") {
				t.Errorf("the error says too much: %v", err)
			}
		})
	}
}
