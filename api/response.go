package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
)

var (
	// ErrUnauthorized identifies an HTTP 401 response.
	ErrUnauthorized = errors.New("api: unauthorized")
	// ErrForbidden identifies an HTTP 403 response.
	ErrForbidden = errors.New("api: forbidden")
	// ErrAccessDenied identifies a Rukovoditel error_code of "access_denied".
	ErrAccessDenied = errors.New("api: access denied")
	// ErrLoginFailed identifies a Rukovoditel error_code of "login_fail".
	ErrLoginFailed = errors.New("api: login failed")
	// ErrResourceUnavailable identifies an HTTP 404/410 response or a failed connection.
	ErrResourceUnavailable = errors.New("api: resource unavailable")
)

// Response is the common API envelope; Data keeps the action-specific JSON.
type Response struct {
	Status string          `json:"status"`
	Data   json.RawMessage `json:"data"`
}

// HTTPError reports a non-2xx response and retains its raw body.
type HTTPError struct {
	StatusCode int
	Body       []byte
}

// Error returns a message without including the response body.
func (e *HTTPError) Error() string {
	return fmt.Sprintf("api: unexpected HTTP status %d", e.StatusCode)
}

// Is classifies HTTP errors without inspecting their potentially sensitive bodies.
func (e *HTTPError) Is(target error) bool {
	switch target {
	case ErrUnauthorized:
		return e.StatusCode == http.StatusUnauthorized
	case ErrForbidden:
		return e.StatusCode == http.StatusForbidden
	case ErrResourceUnavailable:
		return e.StatusCode == http.StatusNotFound || e.StatusCode == http.StatusGone
	case ErrAccessDenied:
		return hasAPIErrorCode(e.Body, "access_denied")
	case ErrLoginFailed:
		return hasAPIErrorCode(e.Body, "login_fail")
	}
	return false
}

// APIError reports an unsuccessful API status and retains the raw response.
type APIError struct {
	Status string
	Data   json.RawMessage
	Body   []byte
}

// Error returns a message without including response data.
func (e *APIError) Error() string {
	return "api: unsuccessful status"
}

// Is classifies a confirmed Rukovoditel access denial without exposing its body.
func (e *APIError) Is(target error) bool {
	switch target {
	case ErrAccessDenied:
		return hasAPIErrorCode(e.Body, "access_denied")
	case ErrLoginFailed:
		return hasAPIErrorCode(e.Body, "login_fail")
	}
	return false
}

func hasAPIErrorCode(body []byte, code string) bool {
	var envelope struct {
		Status    string `json:"status"`
		ErrorCode string `json:"error_code"`
	}
	return json.Unmarshal(body, &envelope) == nil &&
		envelope.Status == "error" && envelope.ErrorCode == code
}

type safeCause struct {
	op          string
	cause       error
	unavailable bool
}

func (e *safeCause) Error() string {
	return "api: " + e.op + " failed"
}

func (e *safeCause) Unwrap() error { return e.cause }

func (e *safeCause) Is(target error) bool {
	return target == ErrResourceUnavailable && e.unavailable
}

func (c *Client) safeError(op string, err error) error {
	return &safeCause{op: op, cause: err}
}
