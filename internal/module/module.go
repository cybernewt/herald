// Package module defines what a herald module is.
//
// There are two kinds. A Publisher puts the posts somewhere, and runs every time. An Announcer tells people about a
// post, and runs once for each new post, after every publisher has succeeded.
package module

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/cybernewt/herald/internal/post"
)

// Module is what both kinds have in common.
type Module interface {
	// Name identifies the module in the log and in the record of announcements: lowercase words joined by hyphens.
	// Never change the name of an announcer in use, or it will announce its posts again.
	Name() string
	// Secrets names the environment variables the module needs. It gets no others.
	Secrets() []string
}

// Publisher puts the posts somewhere.
type Publisher interface {
	Module
	// Publish makes the published posts match the snapshot, and returns once they do. It runs every time, so doing
	// it again must be harmless. If it fails, nothing is announced.
	Publish(ctx context.Context, snapshot post.Snapshot, tools Tools) error
}

// Announcer tells people about a post.
type Announcer interface {
	Module
	// Since is when the module starts: it never announces a post published before then.
	Since() time.Time
	// Announce announces one post, and returns the address of the announcement, or "" if it has none.
	//
	// An error means that the announcement may have gone out, so herald will not try again by itself. When it
	// certainly did not go out, wrap the error in NotSent, and herald tries again on the next run.
	Announce(ctx context.Context, p post.Post, tools Tools) (url string, err error)
}

// Tools is what herald gives a module to work with.
type Tools struct {
	HTTP *http.Client
	// Secrets holds the value of each secret the module asked for.
	Secrets map[string]string
	// Log writes a line to the log, which is public: never log a secret.
	Log func(format string, args ...any)
}

type notSent struct{ error }

func (e notSent) Unwrap() error { return e.error }

// NotSent marks err as meaning that the announcement certainly did not go out.
func NotSent(err error) error { return notSent{err} }

// IsNotSent says whether err was marked by NotSent.
func IsNotSent(err error) bool {
	var marked notSent
	return errors.As(err, &marked)
}

// StatusError is an answer that was not a success.
type StatusError struct {
	Code int
	Body string
}

func (e *StatusError) Error() string { return fmt.Sprintf("HTTP %d: %s", e.Code, e.Body) }

const (
	maxAnswer      = 1 << 20 // How much of an answer is read, in bytes.
	maxErrorAnswer = 300     // How much of a failed answer goes into the error, in bytes.
)

// PostJSON sends body as JSON to url and returns the answer. If token is not empty it is sent as a bearer token.
//
// An answer other than 2xx is a *StatusError. The error is marked NotSent when the request was never made or was
// refused (4xx). After a lost connection or a 5xx the other side may still have acted on it.
func (t Tools) PostJSON(ctx context.Context, url, token string, body any) ([]byte, error) {
	data, err := json.Marshal(body)
	if err != nil {
		return nil, NotSent(err)
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(data))
	if err != nil {
		return nil, NotSent(err)
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Accept", "application/json")
	request.Header.Set("User-Agent", "cybernewt-herald")
	if token != "" {
		request.Header.Set("Authorization", "Bearer "+token)
	}
	response, err := t.HTTP.Do(request)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	answer, err := io.ReadAll(io.LimitReader(response.Body, maxAnswer))
	if response.StatusCode/100 != 2 {
		failure := &StatusError{response.StatusCode, strings.ToValidUTF8(string(answer[:min(len(answer), maxErrorAnswer)]), "")}
		if response.StatusCode/100 == 4 {
			return nil, NotSent(failure)
		}
		return nil, failure
	}
	return answer, err
}
