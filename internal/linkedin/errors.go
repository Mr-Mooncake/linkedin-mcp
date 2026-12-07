package linkedin

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
)

// These say what went wrong in plain words. Check for them with errors.Is.
var (
	// ErrUnauthorized means the access token has expired or was revoked.
	ErrUnauthorized = errors.New("LinkedIn rejected the access token: run linkedin-mcp login")

	// ErrForbidden means the token lacks a permission the call needs.
	ErrForbidden = errors.New("LinkedIn refused the request: the app is missing a permission " +
		"(check that Share on LinkedIn is added to your app, then run linkedin-mcp login)")

	// ErrInvalidContent means LinkedIn would not accept the post as written.
	ErrInvalidContent = errors.New("LinkedIn rejected the post content")

	// ErrRateLimited means the daily request limit was hit.
	ErrRateLimited = errors.New("LinkedIn's request limit was reached: wait before trying again (the daily limit resets at midnight UTC)")

	// ErrNotFound means the post does not exist or is not this member's.
	ErrNotFound = errors.New("LinkedIn could not find that post")
)

// APIError is a failed LinkedIn API call. Its message starts with a plain
// explanation and ends with what LinkedIn said.
type APIError struct {
	Status  int    // HTTP status code
	Code    string // LinkedIn's error code, such as ACCESS_DENIED
	Message string // LinkedIn's own message, or the start of the body

	kind error // one of the Err values above, or nil
}

func (e *APIError) Error() string {
	msg := fmt.Sprintf("LinkedIn returned HTTP %d", e.Status)
	if e.kind != nil {
		msg = e.kind.Error()
	}
	detail := e.Message
	if detail == "" {
		detail = e.Code
	}
	if detail == "" {
		return msg
	}
	return fmt.Sprintf("%s (LinkedIn said: %s)", msg, detail)
}

// Unwrap lets errors.Is match the plain Err values.
func (e *APIError) Unwrap() error { return e.kind }

// newAPIError turns a non-success response into an APIError. It reads only
// the start of the body, so a large error page cannot flood the terminal.
func newAPIError(resp *http.Response) error {
	e := &APIError{Status: resp.StatusCode}
	switch resp.StatusCode {
	case http.StatusUnauthorized:
		e.kind = ErrUnauthorized
	case http.StatusForbidden:
		e.kind = ErrForbidden
	case http.StatusBadRequest, http.StatusUnprocessableEntity:
		e.kind = ErrInvalidContent
	case http.StatusTooManyRequests:
		e.kind = ErrRateLimited
	case http.StatusNotFound:
		e.kind = ErrNotFound
	}

	body, _ := io.ReadAll(io.LimitReader(resp.Body, 2000))
	var parsed struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	}
	if json.Unmarshal(body, &parsed) == nil && (parsed.Code != "" || parsed.Message != "") {
		e.Code, e.Message = parsed.Code, parsed.Message
	} else {
		text := strings.TrimSpace(string(body))
		if len(text) > 300 {
			text = text[:300]
		}
		e.Message = text
	}
	return e
}
