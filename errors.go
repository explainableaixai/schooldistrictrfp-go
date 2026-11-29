package schooldistrictrfp

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// Sentinel errors. Every error returned by this package is an *Error, and
// errors.Is(err, ErrX) reports which class it belongs to.
var (
	// ErrAuthentication matches 401 and 403 responses (missing_api_key,
	// invalid_api_key, key_revoked, key_expired).
	ErrAuthentication = errors.New("schooldistrictrfp: authentication error")
	// ErrInvalidRequest matches 400 and 405 responses.
	ErrInvalidRequest = errors.New("schooldistrictrfp: invalid request")
	// ErrNotFound matches 404 responses.
	ErrNotFound = errors.New("schooldistrictrfp: not found")
	// ErrRateLimit matches 429 responses (rate_limited,
	// daily_quota_exceeded, too_many_failed_attempts).
	ErrRateLimit = errors.New("schooldistrictrfp: rate limited")
	// ErrServer matches 5xx responses.
	ErrServer = errors.New("schooldistrictrfp: server error")
	// ErrKeyFormat matches a missing or malformed API key. It is returned
	// by New before any request is made.
	ErrKeyFormat = errors.New("schooldistrictrfp: bad API key format")
	// ErrNetwork matches transport failures (DNS, TLS, timeouts, broken
	// connections). The underlying error is available through errors.Unwrap.
	ErrNetwork = errors.New("schooldistrictrfp: network error")
)

// Error is the base error type (SchoolDistrictRfpError in the other
// clients). Status is 0 for key format and network errors.
type Error struct {
	Status        int
	Code          string
	Message       string
	Param         string
	RequestID     string
	Documentation string
	// RetryAfter is set for 429 responses that carried a Retry-After header.
	RetryAfter time.Duration
	kind       error
	cause      error
}

func (e *Error) Error() string {
	var b strings.Builder
	b.WriteString("schooldistrictrfp: ")
	if e.Status > 0 {
		b.WriteString(strconv.Itoa(e.Status))
		b.WriteString(" ")
	}
	if e.Code != "" {
		b.WriteString(e.Code)
		b.WriteString(": ")
	}
	b.WriteString(e.Message)
	if e.Param != "" {
		fmt.Fprintf(&b, " (param %s)", e.Param)
	}
	if e.RequestID != "" {
		fmt.Fprintf(&b, " [request %s]", e.RequestID)
	}
	return b.String()
}

// Is reports whether target is the sentinel for this error's class.
func (e *Error) Is(target error) bool {
	return e.kind != nil && target == e.kind
}

// Unwrap returns the transport error for network failures.
func (e *Error) Unwrap() error { return e.cause }

// Kind returns the sentinel for this error's class (ErrNotFound and so on).
func (e *Error) Kind() error { return e.kind }

func kindForStatus(status int) error {
	switch {
	case status == 401 || status == 403:
		return ErrAuthentication
	case status == 400 || status == 405:
		return ErrInvalidRequest
	case status == 404:
		return ErrNotFound
	case status == 429:
		return ErrRateLimit
	case status >= 500:
		return ErrServer
	default:
		return nil
	}
}

type errorBody struct {
	Error struct {
		Status        int    `json:"status"`
		Code          string `json:"code"`
		Message       string `json:"message"`
		Param         string `json:"param"`
		RequestID     string `json:"request_id"`
		Documentation string `json:"documentation"`
	} `json:"error"`
}

// apiError builds an *Error from a non-2xx response.
func apiError(status int, h http.Header, body []byte) *Error {
	e := &Error{Status: status, kind: kindForStatus(status)}
	var eb errorBody
	if json.Unmarshal(body, &eb) == nil && eb.Error.Code != "" {
		e.Code = eb.Error.Code
		e.Message = eb.Error.Message
		e.Param = eb.Error.Param
		e.RequestID = eb.Error.RequestID
		e.Documentation = eb.Error.Documentation
	} else {
		e.Code = "http_" + strconv.Itoa(status)
		e.Message = http.StatusText(status)
		if e.Message == "" {
			e.Message = "unexpected response"
		}
	}
	if e.RequestID == "" {
		e.RequestID = h.Get("X-Request-Id")
	}
	if e.kind == nil {
		// Unexpected status codes (3xx without redirect, 402, 409...) still
		// need a class; treat them as invalid requests.
		e.kind = ErrInvalidRequest
	}
	if ra, ok := parseRetryAfter(h.Get("Retry-After")); ok {
		e.RetryAfter = ra
	}
	return e
}

func keyError(msg string) *Error {
	return &Error{Code: "key_format", Message: msg, kind: ErrKeyFormat}
}

func networkError(err error) *Error {
	return &Error{Code: "network_error", Message: err.Error(), kind: ErrNetwork, cause: err}
}

func parseRetryAfter(v string) (time.Duration, bool) {
	v = strings.TrimSpace(v)
	if v == "" {
		return 0, false
	}
	if n, err := strconv.ParseFloat(v, 64); err == nil && n >= 0 {
		return time.Duration(n * float64(time.Second)), true
	}
	if t, err := http.ParseTime(v); err == nil {
		d := time.Until(t)
		if d < 0 {
			d = 0
		}
		return d, true
	}
	return 0, false
}
