// Package schooldistrictrfp is a Go client for the SchoolDistrictRFP.com
// REST API: Texas school board contract items with renewal and end dates,
// Texas Form 1295 certificates, suppliers, US school districts with NCES
// IDs, and board meetings with agenda items from 43 states.
//
//	c, err := schooldistrictrfp.New("") // key from SCHOOLDISTRICTRFP_API_KEY
//	if err != nil {
//		log.Fatal(err)
//	}
//	page, err := c.Renewals(ctx, schooldistrictrfp.Params{
//		"within_days": 120,
//		"category":    []string{"transportation", "food-nutrition"},
//	})
//
// Every call takes a context.Context. The package uses the standard library
// only and a Client is safe for concurrent use.
package schooldistrictrfp

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Version is the client version.
const Version = "1.0.0"

// DefaultBaseURL is the API root.
const DefaultBaseURL = "https://www.schooldistrictrfp.com/api/v1"

// DefaultTimeout is the per-request timeout, body included.
const DefaultTimeout = 30 * time.Second

// DefaultMaxRetries is how often a 429 rate_limited or a 503 is retried.
const DefaultMaxRetries = 2

// KeyEnv is read when New gets an empty key.
const KeyEnv = "SCHOOLDISTRICTRFP_API_KEY"

// DefaultUserAgent is sent unless WithUserAgent is used.
const DefaultUserAgent = "schooldistrictrfp-go/" + Version + " (+https://www.schooldistrictrfp.com/api/)"

// maxRetryWait caps the Retry-After wait.
const maxRetryWait = 60 * time.Second

// defaultRetryWait is used when a retryable response has no Retry-After.
const defaultRetryWait = 2 * time.Second

var keyRe = regexp.MustCompile(`^sdr_[A-Za-z0-9_]{20,80}$`)

// Record is one JSON object from the API, decoded with encoding/json
// (numbers are float64, lists are []any, null is nil).
type Record = map[string]any

// Client calls the API with one key. Create it with New.
type Client struct {
	key        string
	baseURL    *url.URL
	userAgent  string
	maxRetries int
	hc         *http.Client
	sleep      func(context.Context, time.Duration) error
}

// Option configures a Client.
type Option func(*Client) error

// WithBaseURL points the client at another API root (a staging host or a
// local test server). The path is kept, so pass the /api/v1 part too.
func WithBaseURL(raw string) Option {
	return func(c *Client) error {
		u, err := url.Parse(strings.TrimRight(raw, "/"))
		if err != nil || u.Scheme == "" || u.Host == "" {
			return &Error{Code: "invalid_option", Message: "base URL must be absolute", kind: ErrInvalidRequest}
		}
		c.baseURL = u
		return nil
	}
}

// WithTimeout sets the per-request timeout of the default HTTP client.
func WithTimeout(d time.Duration) Option {
	return func(c *Client) error {
		c.hc.Timeout = d
		return nil
	}
}

// WithUserAgent replaces the User-Agent header.
func WithUserAgent(ua string) Option {
	return func(c *Client) error {
		c.userAgent = ua
		return nil
	}
}

// WithMaxRetries sets how often a rate_limited 429 or a 503 is retried.
// Zero turns retries off.
func WithMaxRetries(n int) Option {
	return func(c *Client) error {
		if n < 0 {
			n = 0
		}
		c.maxRetries = n
		return nil
	}
}

// WithHTTPClient uses your own *http.Client (for a proxy, custom TLS or a
// shared transport). WithTimeout then changes that client's Timeout.
func WithHTTPClient(hc *http.Client) Option {
	return func(c *Client) error {
		if hc != nil {
			c.hc = hc
		}
		return nil
	}
}

// New returns a Client. An empty key falls back to the
// SCHOOLDISTRICTRFP_API_KEY environment variable. The key is checked
// against ^sdr_[A-Za-z0-9_]{20,80}$ before anything is sent; a mismatch
// returns an *Error matching ErrKeyFormat and the key is never included in
// the message.
func New(key string, opts ...Option) (*Client, error) {
	key = strings.TrimSpace(key)
	if key == "" {
		key = strings.TrimSpace(os.Getenv(KeyEnv))
	}
	if key == "" {
		return nil, keyError("no API key: pass one to New or set " + KeyEnv)
	}
	if !keyRe.MatchString(key) {
		return nil, keyError("API key format not recognised: expected sdr_ followed by 20 to 80 letters, digits or underscores")
	}
	base, _ := url.Parse(DefaultBaseURL)
	c := &Client{
		key:        key,
		baseURL:    base,
		userAgent:  DefaultUserAgent,
		maxRetries: DefaultMaxRetries,
		hc:         &http.Client{Timeout: DefaultTimeout},
		sleep:      sleepCtx,
	}
	for _, o := range opts {
		if err := o(c); err != nil {
			return nil, err
		}
	}
	return c, nil
}

// String hides the key.
func (c *Client) String() string {
	return "schooldistrictrfp.Client{base: " + c.baseURL.String() + "}"
}

// GoString hides the key from %#v.
func (c *Client) GoString() string { return c.String() }

// BaseURL returns the API root in use.
func (c *Client) BaseURL() string { return c.baseURL.String() }

func sleepCtx(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return ctx.Err()
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// response is one finished HTTP exchange with a 2xx status.
type response struct {
	status int
	header http.Header
	body   []byte
}

// endpoint joins the base path and an API path such as "/contracts".
func (c *Client) endpoint(path string, q url.Values) string {
	if path != "" && !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	// path is already escaped (escapeID), so join strings, not url.URL.Path.
	target := strings.TrimRight(c.baseURL.String(), "/") + path
	if enc := q.Encode(); enc != "" {
		target += "?" + enc
	}
	return target
}

// get performs one GET with retries and returns the 2xx response.
func (c *Client) get(ctx context.Context, path string, q url.Values, accept string) (*response, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	target := c.endpoint(path, q)
	for attempt := 0; ; attempt++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
		if err != nil {
			return nil, networkError(err)
		}
		req.Header.Set("X-API-Key", c.key)
		req.Header.Set("User-Agent", c.userAgent)
		req.Header.Set("Accept", accept)
		resp, err := c.hc.Do(req)
		if err != nil {
			return nil, networkError(err)
		}
		body, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil {
			return nil, networkError(err)
		}
		if resp.StatusCode >= 200 && resp.StatusCode < 300 {
			return &response{status: resp.StatusCode, header: resp.Header, body: body}, nil
		}
		apiErr := apiError(resp.StatusCode, resp.Header, body)
		if attempt < c.maxRetries && retryable(apiErr) {
			wait := defaultRetryWait
			if d, ok := parseRetryAfter(resp.Header.Get("Retry-After")); ok {
				wait = d
			}
			if wait > maxRetryWait {
				wait = maxRetryWait
			}
			if err := c.sleep(ctx, wait); err != nil {
				return nil, networkError(err)
			}
			continue
		}
		return nil, apiErr
	}
}

// retryable is true for 429 rate_limited and for 503. A daily quota, too
// many failed key attempts and every other 4xx are final.
func retryable(e *Error) bool {
	if e.Status == http.StatusServiceUnavailable {
		return true
	}
	return e.Status == http.StatusTooManyRequests && e.Code == "rate_limited"
}

// getJSON decodes a 2xx JSON response into out.
func (c *Client) getJSON(ctx context.Context, path string, q url.Values, out any) (*response, error) {
	r, err := c.get(ctx, path, q, "application/json")
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(r.body, out); err != nil {
		return nil, &Error{Status: r.status, Code: "invalid_json", Message: "response is not valid JSON: " + err.Error(),
			RequestID: r.header.Get("X-Request-Id"), kind: ErrServer, cause: err}
	}
	return r, nil
}

// RateInfo holds the rate limit headers of one response. Integer fields
// are -1 when the header was absent.
type RateInfo struct {
	Limit          int
	Remaining      int
	Reset          int64 // unix seconds
	QuotaRemaining int
	RequestID      string
}

// ResetTime returns Reset as a time.Time (zero when unknown).
func (r RateInfo) ResetTime() time.Time {
	if r.Reset <= 0 {
		return time.Time{}
	}
	return time.Unix(r.Reset, 0)
}

func parseRate(h http.Header) RateInfo {
	num := func(name string) int64 {
		v := strings.TrimSpace(h.Get(name))
		if v == "" {
			return -1
		}
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil {
			return -1
		}
		return n
	}
	return RateInfo{
		Limit:          int(num("X-RateLimit-Limit")),
		Remaining:      int(num("X-RateLimit-Remaining")),
		Reset:          num("X-RateLimit-Reset"),
		QuotaRemaining: int(num("X-Quota-Requests-Remaining")),
		RequestID:      h.Get("X-Request-Id"),
	}
}

// Meta is the meta block of a list response. Categories only fills Total.
type Meta struct {
	Page    int    `json:"page"`
	PerPage int    `json:"per_page"`
	Total   int    `json:"total"`
	Pages   int    `json:"pages"`
	Sort    string `json:"sort"`
}

// Links holds the self, next and prev URLs. Next and Prev are empty at the
// ends of the result set.
type Links struct {
	Self string `json:"self"`
	Next string `json:"next"`
	Prev string `json:"prev"`
}

// Page is one page of a list endpoint.
type Page struct {
	Data  []Record
	Meta  Meta
	Links Links
	Rate  RateInfo
	raw   json.RawMessage
}

// HasNext reports whether links.next is set.
func (p *Page) HasNext() bool { return p.Links.Next != "" }

// Decode unmarshals the data array into v, for example a *[]MyContract
// struct slice with the json tags you need.
func (p *Page) Decode(v any) error { return json.Unmarshal(p.raw, v) }

type pageBody struct {
	Data  json.RawMessage `json:"data"`
	Meta  Meta            `json:"meta"`
	Links Links           `json:"links"`
}

func (c *Client) page(ctx context.Context, path string, params Params) (*Page, error) {
	q, err := params.Values()
	if err != nil {
		return nil, err
	}
	var pb pageBody
	r, err := c.getJSON(ctx, path, q, &pb)
	if err != nil {
		return nil, err
	}
	p := &Page{Meta: pb.Meta, Links: pb.Links, Rate: parseRate(r.header), raw: pb.Data}
	if len(pb.Data) > 0 && string(pb.Data) != "null" {
		if err := json.Unmarshal(pb.Data, &p.Data); err != nil {
			return nil, &Error{Status: r.status, Code: "invalid_json", Message: "data is not a list: " + err.Error(), kind: ErrServer, cause: err}
		}
	}
	return p, nil
}

// one fetches a single record and unwraps {"data": {...}}. Bodies without
// a data object (the index) are returned whole.
func (c *Client) one(ctx context.Context, path string, q url.Values) (Record, error) {
	var body Record
	if _, err := c.getJSON(ctx, path, q, &body); err != nil {
		return nil, err
	}
	if d, ok := body["data"].(map[string]any); ok {
		return d, nil
	}
	return body, nil
}
