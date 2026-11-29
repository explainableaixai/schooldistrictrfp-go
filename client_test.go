package schooldistrictrfp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

const testKey = "sdr_live_AbCdEfGh0123456789IjKlMnOpQrSt"

type fixture struct {
	Status  int               `json:"status"`
	Body    json.RawMessage   `json:"body"`
	Headers map[string]string `json:"headers"`
}

func loadFixtures(t *testing.T) map[string]fixture {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "api_fixtures.json"))
	if err != nil {
		t.Fatal(err)
	}
	var f map[string]fixture
	if err := json.Unmarshal(b, &f); err != nil {
		t.Fatal(err)
	}
	return f
}

// recorder keeps every request the test server saw.
type recorder struct {
	mu   sync.Mutex
	reqs []*http.Request
}

func (r *recorder) add(req *http.Request) {
	r.mu.Lock()
	r.reqs = append(r.reqs, req.Clone(context.Background()))
	r.mu.Unlock()
}

func (r *recorder) count() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.reqs)
}

func (r *recorder) last() *http.Request {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.reqs[len(r.reqs)-1]
}

func serve(t *testing.T, h http.HandlerFunc) (*Client, *recorder) {
	t.Helper()
	rec := &recorder{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		rec.add(req)
		h(w, req)
	}))
	t.Cleanup(srv.Close)
	c, err := New(testKey, WithBaseURL(srv.URL+"/api/v1"))
	if err != nil {
		t.Fatal(err)
	}
	c.sleep = func(context.Context, time.Duration) error { return nil }
	return c, rec
}

func writeJSON(w http.ResponseWriter, status int, body []byte) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	w.Write(body)
}

// withNext rewrites a list fixture so links.next is set or null.
func withNext(t *testing.T, body json.RawMessage, page int, last bool) []byte {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(body, &m); err != nil {
		t.Fatal(err)
	}
	meta := m["meta"].(map[string]any)
	meta["page"] = page
	links := m["links"].(map[string]any)
	if last {
		links["next"] = nil
	}
	out, _ := json.Marshal(m)
	return out
}

func TestKeyValidation(t *testing.T) {
	t.Setenv(KeyEnv, "")
	for _, bad := range []string{
		"", "sdr_short", "abc_live_AbCdEfGh0123456789IjKlMnOpQrSt",
		"sdr_live_AbCdEfGh0123456789-IjKlMnOpQrSt", "sdr_" + strings.Repeat("a", 81),
		"sdr_live_AbCdEfGh0123456789IjKl?key=1",
	} {
		_, err := New(bad)
		if !errors.Is(err, ErrKeyFormat) {
			t.Fatalf("New(%q) = %v, want ErrKeyFormat", bad, err)
		}
		var e *Error
		if !errors.As(err, &e) || e.Status != 0 {
			t.Fatalf("want *Error with status 0, got %#v", err)
		}
		if bad != "" && strings.Contains(err.Error(), bad) {
			t.Fatalf("key echoed in error: %v", err)
		}
	}
	if _, err := New(testKey); err != nil {
		t.Fatal(err)
	}
	if _, err := New("  " + testKey + "\n"); err != nil {
		t.Fatal(err)
	}
	t.Setenv(KeyEnv, testKey)
	c, err := New("")
	if err != nil {
		t.Fatal(err)
	}
	if s := fmt.Sprintf("%v %+v %#v %s", c, c, c, c); strings.Contains(s, testKey) {
		t.Fatal("key printed by fmt")
	}
}

func TestBadKeySendsNothing(t *testing.T) {
	hits := 0
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { hits++ }))
	defer srv.Close()
	if _, err := New("sdr_bad", WithBaseURL(srv.URL)); err == nil {
		t.Fatal("expected error")
	}
	if hits != 0 {
		t.Fatal("request sent with a bad key")
	}
}

func TestHeadersAndQuery(t *testing.T) {
	f := loadFixtures(t)
	c, rec := serve(t, func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, f["contracts_page"].Body)
	})
	min := 50000
	var noValue *string
	_, err := c.Contracts(context.Background(), Params{
		"category":            []string{"transportation", "food-nutrition"},
		"district":            []int{4823640, 4825170},
		"has_renewal_options": true,
		"multi_award":         false,
		"min_value":           &min,
		"supplier_name":       nil,
		"q":                   noValue,
		"end_from":            time.Date(2027, 1, 5, 0, 0, 0, 0, time.UTC),
		"max_value":           2500000.5,
	})
	if err != nil {
		t.Fatal(err)
	}
	r := rec.last()
	if got := r.Header.Get("X-API-Key"); got != testKey {
		t.Fatalf("X-API-Key = %q", got)
	}
	if r.Header.Get("Authorization") != "" {
		t.Fatal("unexpected Authorization header")
	}
	if ua := r.Header.Get("User-Agent"); ua != "schooldistrictrfp-go/1.0.0 (+https://www.schooldistrictrfp.com/api/)" {
		t.Fatalf("User-Agent = %q", ua)
	}
	if r.URL.Path != "/api/v1/contracts" {
		t.Fatalf("path = %q", r.URL.Path)
	}
	q := r.URL.Query()
	want := map[string]string{
		"category":            "transportation,food-nutrition",
		"district":            "4823640,4825170",
		"has_renewal_options": "true",
		"multi_award":         "false",
		"min_value":           "50000",
		"end_from":            "2027-01-05",
		"max_value":           "2500000.5",
	}
	for k, v := range want {
		if q.Get(k) != v {
			t.Errorf("%s = %q, want %q", k, q.Get(k), v)
		}
	}
	for _, k := range []string{"supplier_name", "q"} {
		if _, ok := q[k]; ok {
			t.Errorf("%s should be dropped", k)
		}
	}
	if strings.Contains(r.URL.RawQuery, "sdr_") {
		t.Fatal("key leaked into query string")
	}
}

func TestPathIDsEscaped(t *testing.T) {
	f := loadFixtures(t)
	c, rec := serve(t, func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, f["district"].Body)
	})
	if _, err := c.Supplier(context.Background(), "a b/c?d"); err != nil {
		t.Fatal(err)
	}
	if got := rec.last().URL.EscapedPath(); got != "/api/v1/suppliers/a%20b%2Fc%3Fd" {
		t.Fatalf("escaped path = %q", got)
	}
	if _, err := c.Contract(context.Background(), " "); !errors.Is(err, ErrInvalidRequest) {
		t.Fatalf("empty ID: %v", err)
	}
}

func TestPageAndRateHeaders(t *testing.T) {
	f := loadFixtures(t)
	c, _ := serve(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-RateLimit-Limit", "30")
		w.Header().Set("X-RateLimit-Remaining", "29")
		w.Header().Set("X-RateLimit-Reset", "1795000000")
		w.Header().Set("X-Quota-Requests-Remaining", "296")
		w.Header().Set("X-Request-Id", "req123")
		writeJSON(w, 200, f["renewals_page"].Body)
	})
	p, err := c.Renewals(context.Background(), Params{"within_days": 365, "per_page": 2})
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Data) != 2 || p.Data[1]["id"] != "C000520" || p.Data[1]["days_to_end"].(float64) != 1 {
		t.Fatalf("data = %+v", p.Data)
	}
	if p.Meta.Total != 1774 || p.Meta.Pages != 887 || p.Meta.Sort != "end_date" || p.Meta.PerPage != 2 {
		t.Fatalf("meta = %+v", p.Meta)
	}
	if !p.HasNext() || p.Links.Prev != "" {
		t.Fatalf("links = %+v", p.Links)
	}
	want := RateInfo{Limit: 30, Remaining: 29, Reset: 1795000000, QuotaRemaining: 296, RequestID: "req123"}
	if p.Rate != want {
		t.Fatalf("rate = %+v", p.Rate)
	}
	if p.Rate.ResetTime().Unix() != 1795000000 {
		t.Fatal("ResetTime")
	}
	var typed []struct {
		ID      string `json:"id"`
		EndDate string `json:"end_date"`
	}
	if err := p.Decode(&typed); err != nil || typed[1].EndDate != "2026-11-30" {
		t.Fatalf("Decode: %v %+v", err, typed)
	}
}

func TestRateMissingHeaders(t *testing.T) {
	f := loadFixtures(t)
	c, _ := serve(t, func(w http.ResponseWriter, r *http.Request) { writeJSON(w, 200, f["categories"].Body) })
	p, err := c.Categories(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Data) != 23 || p.Meta.Total != 23 || p.Rate.Limit != -1 || p.Rate.QuotaRemaining != -1 {
		t.Fatalf("categories page = %d %+v %+v", len(p.Data), p.Meta, p.Rate)
	}
}

func TestSingleRecordsAndUsage(t *testing.T) {
	f := loadFixtures(t)
	c, rec := serve(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/api/v1/usage":
			writeJSON(w, 200, f["usage"].Body)
		case r.URL.Path == "/api/v1/":
			writeJSON(w, 200, []byte(`{"name":"SchoolDistrictRFP.com API","version":"v1"}`))
		default:
			writeJSON(w, 200, f["district"].Body)
		}
	})
	ctx := context.Background()
	d, err := c.District(ctx, "4825170")
	if err != nil || d["name"] != "KATY ISD" {
		t.Fatalf("district: %v %v", err, d["name"])
	}
	if _, ok := d["upcoming_renewals"].([]any); !ok {
		t.Fatal("upcoming_renewals missing")
	}
	u, err := c.Usage(ctx, 7)
	if err != nil || rec.last().URL.Query().Get("days") != "7" {
		t.Fatalf("usage: %v %s", err, rec.last().URL.RawQuery)
	}
	if u["limits"].(map[string]any)["requests_per_minute"].(float64) != 30 {
		t.Fatal("usage limits")
	}
	if _, err := c.Usage(ctx, 0); err != nil || rec.last().URL.RawQuery != "" {
		t.Fatalf("usage without days: %v %q", err, rec.last().URL.RawQuery)
	}
	idx, err := c.Index(ctx)
	if err != nil || idx["version"] != "v1" {
		t.Fatalf("index: %v %v", err, idx)
	}
}

func TestEveryListMethodPath(t *testing.T) {
	f := loadFixtures(t)
	c, rec := serve(t, func(w http.ResponseWriter, r *http.Request) { writeJSON(w, 200, f["meetings_page"].Body) })
	ctx := context.Background()
	calls := []struct {
		path string
		fn   func() (*Page, error)
	}{
		{"/api/v1/districts", func() (*Page, error) { return c.Districts(ctx, Params{"state": "TX"}) }},
		{"/api/v1/districts/4825170/contracts", func() (*Page, error) { return c.DistrictContracts(ctx, "4825170", nil) }},
		{"/api/v1/certificates", func() (*Page, error) { return c.Certificates(ctx, Params{"district": "4825170"}) }},
		{"/api/v1/suppliers", func() (*Page, error) { return c.Suppliers(ctx, nil) }},
		{"/api/v1/suppliers/x/contracts", func() (*Page, error) { return c.SupplierContracts(ctx, "x", nil) }},
		{"/api/v1/meetings", func() (*Page, error) { return c.Meetings(ctx, Params{"district": "4825170"}) }},
		{"/api/v1/agenda-items", func() (*Page, error) { return c.AgendaItems(ctx, Params{"q": "bus"}) }},
	}
	for _, call := range calls {
		if _, err := call.fn(); err != nil {
			t.Fatalf("%s: %v", call.path, err)
		}
		if got := rec.last().URL.Path; got != call.path {
			t.Fatalf("path = %q, want %q", got, call.path)
		}
	}
	for _, fn := range []func() (Record, error){
		func() (Record, error) { return c.Contract(ctx, "C001819") },
		func() (Record, error) { return c.Certificate(ctx, "2026-1457357") },
		func() (Record, error) { return c.Meeting(ctx, "M0010694") },
	} {
		if _, err := fn(); err != nil {
			t.Fatal(err)
		}
	}
}

func TestIterateTwoPages(t *testing.T) {
	f := loadFixtures(t)
	body := f["contracts_page"].Body
	c, rec := serve(t, func(w http.ResponseWriter, r *http.Request) {
		page := r.URL.Query().Get("page")
		writeJSON(w, 200, withNext(t, body, len(page), page == "2"))
	})
	var ids []string
	err := c.Iterate(context.Background(), "/contracts", Params{"category": "transportation"}, func(r Record) error {
		ids = append(ids, r["id"].(string))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(ids) != 4 || rec.count() != 2 {
		t.Fatalf("ids = %v, requests = %d", ids, rec.count())
	}
	q := rec.last().URL.Query()
	if q.Get("per_page") != "100" || q.Get("page") != "2" || q.Get("category") != "transportation" {
		t.Fatalf("query = %s", rec.last().URL.RawQuery)
	}
	n := 0
	err = c.Iterate(context.Background(), "/contracts", nil, func(Record) error {
		n++
		return ErrStop
	})
	if err != nil || n != 1 {
		t.Fatalf("ErrStop: %v %d", err, n)
	}
}

const csvHeader = "id,leaid,district,suppliers,amount_usd\n"

func csvServer(t *testing.T) (*Client, *recorder) {
	return serve(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("format") != "csv" {
			t.Errorf("format=csv missing: %s", r.URL.RawQuery)
		}
		w.Header().Set("Content-Type", "text/csv; charset=utf-8")
		w.Header().Set("X-Total-Count", "3")
		switch r.URL.Query().Get("page") {
		case "", "1":
			// Same shape as the contracts_csv fixture Link header: an
			// absolute production URL. The client must keep its own host.
			w.Header().Set("Link", `<https://www.schooldistrictrfp.com/api/v1/contracts?category=transportation,food-nutrition&per_page=2&format=csv&page=2>; rel="next"`)
			fmt.Fprint(w, csvHeader+"C042379,4812120,BURKBURNETT ISD,\"Example Supplier A LLC|Example Supplier B LLC\",59803\n"+
				"C042404,4827030,LEANDER ISD,\"line one\nline two\",2000000\n")
		default:
			fmt.Fprint(w, csvHeader+"C000519,4823640,HOUSTON ISD,Example Supplier C LLC,80000000")
		}
	})
}

func TestCSVOnePage(t *testing.T) {
	c, rec := csvServer(t)
	s, err := c.CSV(context.Background(), "/contracts", Params{"category": "transportation"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(s, csvHeader) || strings.Count(s, "C0") != 2 {
		t.Fatalf("csv = %q", s)
	}
	if rec.last().Header.Get("Accept") != "text/csv" {
		t.Fatal("Accept header")
	}
}

func TestDownloadCSVTwoPages(t *testing.T) {
	c, rec := csvServer(t)
	var buf bytes.Buffer
	n, err := c.DownloadCSV(context.Background(), "/contracts", Params{"category": []string{"transportation", "food-nutrition"}}, &buf)
	if err != nil {
		t.Fatal(err)
	}
	if n != 3 || rec.count() != 2 {
		t.Fatalf("rows = %d, requests = %d", n, rec.count())
	}
	out := buf.String()
	if strings.Count(out, "id,leaid") != 1 || !strings.HasSuffix(out, "80000000\n") || !strings.Contains(out, "line one\nline two") {
		t.Fatalf("output = %q", out)
	}
	second := rec.last()
	if second.Host == "www.schooldistrictrfp.com" || second.URL.Query().Get("page") != "2" ||
		second.URL.Query().Get("category") != "transportation,food-nutrition" {
		t.Fatalf("second request = %s %s", second.Host, second.URL.RawQuery)
	}
	if first := rec.reqs[0].URL.Query().Get("per_page"); first != "1000" {
		t.Fatalf("csv per_page = %q", first)
	}

	dir, err := os.MkdirTemp("", "sdr-go-test-")
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "contracts.csv")
	n, err = c.DownloadCSVFile(context.Background(), "/contracts", nil, file)
	if err != nil || n != 3 {
		t.Fatalf("file: %v %d", err, n)
	}
	b, _ := os.ReadFile(file)
	if string(b) != out {
		t.Fatal("file content differs from writer output")
	}
}

func TestErrorClasses(t *testing.T) {
	f := loadFixtures(t)
	body := func(status int, code string) []byte {
		return []byte(fmt.Sprintf(`{"error":{"status":%d,"code":%q,"message":"m","request_id":"rid%d","documentation":"https://www.schooldistrictrfp.com/api/#errors"}}`, status, code, status))
	}
	cases := []struct {
		status int
		body   []byte
		kind   error
		code   string
	}{
		{400, f["error_400"].Body, ErrInvalidRequest, "invalid_parameter"},
		{404, f["error_404"].Body, ErrNotFound, "not_found"},
		{401, body(401, "invalid_api_key"), ErrAuthentication, "invalid_api_key"},
		{403, body(403, "key_revoked"), ErrAuthentication, "key_revoked"},
		{405, body(405, "method_not_allowed"), ErrInvalidRequest, "method_not_allowed"},
		{429, body(429, "too_many_failed_attempts"), ErrRateLimit, "too_many_failed_attempts"},
		{500, body(500, "internal_error"), ErrServer, "internal_error"},
		{502, []byte("<html>bad gateway</html>"), ErrServer, "http_502"},
	}
	for _, tc := range cases {
		tc := tc
		c, rec := serve(t, func(w http.ResponseWriter, r *http.Request) { writeJSON(w, tc.status, tc.body) })
		_, err := c.Contract(context.Background(), "C999999")
		if !errors.Is(err, tc.kind) {
			t.Fatalf("%d: %v is not %v", tc.status, err, tc.kind)
		}
		var e *Error
		if !errors.As(err, &e) || e.Status != tc.status || e.Code != tc.code || e.Kind() != tc.kind {
			t.Fatalf("%d: %+v", tc.status, e)
		}
		if rec.count() != 1 {
			t.Fatalf("%d retried %d times", tc.status, rec.count()-1)
		}
		if strings.Contains(err.Error(), testKey) {
			t.Fatal("key in error text")
		}
	}
	c, _ := serve(t, func(w http.ResponseWriter, r *http.Request) { writeJSON(w, 400, f["error_400"].Body) })
	_, err := c.Contracts(context.Background(), Params{"end_from": "soon"})
	var e *Error
	if !errors.As(err, &e) || e.Param != "end_from" || e.RequestID != "b0dd64b74e59c39a" {
		t.Fatalf("400 details: %+v", e)
	}
}

func TestNetworkErrorWrapped(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	url := srv.URL
	srv.Close()
	c, _ := New(testKey, WithBaseURL(url), WithTimeout(2*time.Second))
	_, err := c.Categories(context.Background())
	var e *Error
	if !errors.As(err, &e) || !errors.Is(err, ErrNetwork) || errors.Unwrap(err) == nil {
		t.Fatalf("network error = %#v", err)
	}
}

func TestRetryOn429ThenSuccess(t *testing.T) {
	f := loadFixtures(t)
	var waits []time.Duration
	first := true
	c, rec := serve(t, func(w http.ResponseWriter, r *http.Request) {
		if first {
			first = false
			w.Header().Set("Retry-After", "0")
			writeJSON(w, 429, []byte(`{"error":{"status":429,"code":"rate_limited","message":"slow down","request_id":"r1"}}`))
			return
		}
		writeJSON(w, 200, f["categories"].Body)
	})
	c.sleep = func(_ context.Context, d time.Duration) error { waits = append(waits, d); return nil }
	p, err := c.Categories(context.Background())
	if err != nil || len(p.Data) != 23 {
		t.Fatalf("after retry: %v", err)
	}
	if rec.count() != 2 || len(waits) != 1 || waits[0] != 0 {
		t.Fatalf("requests = %d, waits = %v", rec.count(), waits)
	}
}

func TestRetryLimitsAndWaits(t *testing.T) {
	var waits []time.Duration
	c, rec := serve(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Retry-After", "600")
		writeJSON(w, 503, []byte(`{"error":{"status":503,"code":"unavailable","message":"down","request_id":"r"}}`))
	})
	c.sleep = func(_ context.Context, d time.Duration) error { waits = append(waits, d); return nil }
	_, err := c.Categories(context.Background())
	if !errors.Is(err, ErrServer) || rec.count() != 3 {
		t.Fatalf("503: %v after %d requests", err, rec.count())
	}
	if len(waits) != 2 || waits[0] != 60*time.Second {
		t.Fatalf("waits = %v (cap 60 s)", waits)
	}

	waits = nil
	c2, rec2 := serve(t, func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 429, []byte(`{"error":{"status":429,"code":"rate_limited","message":"m","request_id":"r"}}`))
	})
	c2.sleep = func(_ context.Context, d time.Duration) error { waits = append(waits, d); return nil }
	_, err = c2.Categories(context.Background())
	var e *Error
	if !errors.As(err, &e) || !errors.Is(err, ErrRateLimit) || rec2.count() != 3 || waits[0] != 2*time.Second {
		t.Fatalf("429 without Retry-After: %v %d %v", err, rec2.count(), waits)
	}
}

func TestNoRetryOnDailyQuota(t *testing.T) {
	c, rec := serve(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Retry-After", "0")
		writeJSON(w, 429, []byte(`{"error":{"status":429,"code":"daily_quota_exceeded","message":"quota","request_id":"q"}}`))
	})
	_, err := c.Renewals(context.Background(), nil)
	var e *Error
	if !errors.As(err, &e) || !errors.Is(err, ErrRateLimit) || e.Code != "daily_quota_exceeded" {
		t.Fatalf("quota error = %v", err)
	}
	if rec.count() != 1 {
		t.Fatalf("daily quota retried: %d requests", rec.count())
	}
	if e.RetryAfter != 0 {
		t.Fatalf("RetryAfter = %v", e.RetryAfter)
	}
}

func TestMaxRetriesZeroAndContext(t *testing.T) {
	c, rec := serve(t, func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 503, []byte(`{}`))
	})
	WithMaxRetries(0)(c)
	if _, err := c.Categories(context.Background()); !errors.Is(err, ErrServer) || rec.count() != 1 {
		t.Fatalf("max retries 0: %v %d", err, rec.count())
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := c.Categories(ctx); !errors.Is(err, ErrNetwork) || !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled context: %v", err)
	}
}

func TestNextLinkParsing(t *testing.T) {
	h := `<https://x.test/a?category=a,b&page=1>; rel="prev", <https://x.test/a?category=a,b&page=3>; rel="next"`
	if got := nextLink(h); got != "https://x.test/a?category=a,b&page=3" {
		t.Fatalf("nextLink = %q", got)
	}
	if nextLink("") != "" {
		t.Fatal("empty header")
	}
}
