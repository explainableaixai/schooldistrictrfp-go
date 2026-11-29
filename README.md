# schooldistrictrfp-go

Go module for the SchoolDistrictRFP.com REST API. Every method takes a `context.Context`, returns plain structs and maps, and is built on `net/http` from the standard library. Import path: `github.com/explainableaixai/schooldistrictrfp-go`, package name `schooldistrictrfp`.

The API answers questions a K-12 sales or bid team asks every week. Which Texas districts approved a contract in our category, who won it, how much it was worth, and when does it end? Which suppliers filed a Form 1295 certificate with a given district? What did a board put on its agenda last month?

[![Go Reference](https://pkg.go.dev/badge/github.com/explainableaixai/schooldistrictrfp-go.svg)](https://pkg.go.dev/github.com/explainableaixai/schooldistrictrfp-go)

## Contents

1. Install
2. A first request
3. Why end dates matter to a seller
4. Configuring the client
5. Methods
6. Filters and the Params map
7. Pages, iteration and early exit
8. CSV output
9. Errors and errors.Is
10. Rate limits and response headers
11. Worked examples
12. Testing code that uses the client
13. FAQ
14. Links

## Install

```sh
go get github.com/explainableaixai/schooldistrictrfp-go@v1.0.0
```

The module needs Go 1.19 or newer and pulls in nothing outside the standard library. Your `go.sum` gains one line and your binary gains no transitive packages.

Access works through a key that ships with a paid data licence, and the quote form on the site is where you ask for it. There is no anonymous tier. Keys start with `sdr_live_` and the client reads them from `SCHOOLDISTRICTRFP_API_KEY` when you pass an empty string.

## A first request

```go
package main

import (
	"context"
	"fmt"
	"log"
	"time"

	sdr "github.com/explainableaixai/schooldistrictrfp-go"
)

func main() {
	c, err := sdr.New("") // reads SCHOOLDISTRICTRFP_API_KEY
	if err != nil {
		log.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	page, err := c.Renewals(ctx, sdr.Params{
		"state":       "TX",
		"within_days": 120,
		"category":    []string{"transportation", "food-nutrition"},
	})
	if err != nil {
		log.Fatal(err)
	}
	for _, r := range page.Data {
		fmt.Println(r["end_date"], r["district"], r["amount_text"])
	}
	fmt.Println(page.Meta.Total, "matching contracts")
}
```

The first lines of output have this shape:

```text
2026-11-30 HOUSTON ISD $80,000,000
2026-11-30 HOUSTON ISD $1,000,000
...
```

## Why end dates matter to a seller

A contract that a school board approved two years ago is not old news. If it carried a two year term with two optional one-year renewals, the district will decide again, on a date you can work out. That decision is the opening for every competing supplier.

Public procurement in K-12 is slow and calendar driven. A seller who learns about a bid when it is posted has weeks; a seller who knows the end date of the current contract has months to meet the business office, understand the scope and get onto the cooperative contract the district prefers.

This is the problem the API is for. It turns board approvals and certificates into rows with an `end_date`, `days_to_end`, `term` and `renewal_options`, so a Go service can sort by them, filter by category and push the next ninety days into a CRM.

## What the data covers

| Area | What a record holds | Count |
|---|---|---|
| Board approved contracts (Texas) | supplier list, amount in USD, start, end, term, renewal options, co-op vehicle, source link | 42,000+ |
| Form 1295 certificates (Texas, filed since January 2021) | acknowledged date, supplier with city and state, contract number, goods or services | 136,000+ |
| Suppliers | names seen across both sets, district count, contract and certificate counts | 35,000+ |
| Districts | NCES ID (leaid), enrollment, FY2023 spending, capital outlay | 19,700+ |
| Board meetings and agenda items, 43 states | date, ordered items, attachments count | 860,000+ items in 36,000+ meetings |

Records fall into 23 categories, and the whole set is refreshed every week. District IDs are the 7-digit LEA IDs used by the federal [NCES Common Core of Data](https://nces.ed.gov/ccd/), so joining with your own district table is a string match.

## Configuring the client

`New` accepts functional options. Defaults are sensible for a batch job; a request handler usually wants a shorter timeout.

```go
c, err := sdr.New(os.Getenv("SDR_KEY"),
	sdr.WithTimeout(10*time.Second),
	sdr.WithMaxRetries(1),
	sdr.WithUserAgent("acme-crm-sync/2.3"),
	sdr.WithHTTPClient(&http.Client{Transport: myTransport}),
)
```

| Option | Default | Notes |
|---|---|---|
| `WithBaseURL(u)` | `https://www.schooldistrictrfp.com/api/v1` | include the `/api/v1` path |
| `WithTimeout(d)` | 30 s | sets `http.Client.Timeout` |
| `WithMaxRetries(n)` | 2 | applies to 429 `rate_limited` and 503 only |
| `WithUserAgent(s)` | `schooldistrictrfp-go/1.0.0 (+...)` | keep a product name in it |
| `WithHTTPClient(hc)` | a fresh `*http.Client` | for proxies, custom TLS, shared pools |

Key handling is strict on purpose. `New` trims spaces, then matches the key against `^sdr_[A-Za-z0-9_]{20,80}$`. A mismatch returns an `*Error` matching `ErrKeyFormat` before a single packet leaves the process, and the message never repeats the key. `String` and `GoString` on the client print only the base URL, so a stray `%v` in a log line is harmless.

The key travels in the `X-API-Key` header, never in the query string. One `*Client` is safe for concurrent use by many goroutines and shares one connection pool.

## Methods

| Go method | HTTP | Returns |
|---|---|---|
| `Index(ctx)` | `GET /` | `Record` with name, version, endpoints, counts |
| `Districts(ctx, p)` | `GET /districts` | `*Page` |
| `District(ctx, leaid)` | `GET /districts/{leaid}` | `Record` with top suppliers, upcoming renewals |
| `DistrictContracts(ctx, leaid, p)` | `GET /districts/{leaid}/contracts` | `*Page` |
| `Contracts(ctx, p)` | `GET /contracts` | `*Page` |
| `Contract(ctx, id)` | `GET /contracts/{id}` | `Record` |
| `Renewals(ctx, p)` | `GET /renewals` | `*Page` sorted by end date |
| `Certificates(ctx, p)` | `GET /certificates` | `*Page` |
| `Certificate(ctx, id)` | `GET /certificates/{id}` | `Record` |
| `Suppliers(ctx, p)` | `GET /suppliers` | `*Page` |
| `Supplier(ctx, id)` | `GET /suppliers/{id}` | `Record` with districts served |
| `SupplierContracts(ctx, id, p)` | `GET /suppliers/{id}/contracts` | `*Page` |
| `Categories(ctx)` | `GET /categories` | `*Page` with 23 rows |
| `Meetings(ctx, p)` | `GET /meetings` | `*Page` |
| `Meeting(ctx, id)` | `GET /meetings/{id}` | `Record` with items and contracts |
| `AgendaItems(ctx, p)` | `GET /agenda-items` | `*Page` |
| `Usage(ctx, days)` | `GET /usage` | `Record` for your key |
| `Iterate(ctx, path, p, fn)` | any list path | calls `fn` per record |
| `CSV(ctx, path, p)` | any list path | `string`, one page |
| `DownloadCSV(ctx, path, p, w)` | any list path | rows written to an `io.Writer` |
| `DownloadCSVFile(ctx, path, p, file)` | any list path | rows written to a file |

`Record` is an alias for `map[string]any`. Numbers arrive as `float64`, nested lists as `[]any`, and JSON null as `nil`. Path IDs are escaped with `url.PathEscape`, so a supplier ID with odd characters cannot break the URL.

## Filters and the Params map

`Params` is a `map[string]any`. The client turns each value into a query string entry with a few rules that save you from formatting by hand:

- `nil` and nil pointers are left out, so an optional `*string` from a form can go straight in;
- `bool` becomes `true` or `false`;
- slices and arrays are joined with commas, and the API reads a comma as OR inside one filter;
- `time.Time` is written as `YYYY-MM-DD`;
- integers and floats are written in plain decimal notation.

```go
var supplierName *string // nil: not sent
p := sdr.Params{
	"district":            []string{"4823640", "4825170", "4816230"},
	"category":            "software-licences",
	"has_renewal_options": true,
	"min_value":           100000,
	"end_from":            time.Now(),
	"end_to":              time.Now().AddDate(1, 0, 0),
	"supplier_name":       supplierName,
	"sort":                "end_date",
}
```

The most useful contract filters, with what they do:

| Filter | Meaning |
|---|---|
| `state`, `district`, `district_name` | where; `district` accepts as many as 50 leaids |
| `category` | any of the 23 category IDs, comma separated |
| `supplier`, `supplier_name` | up to 20 supplier IDs, or a name search |
| `min_value`, `max_value`, `has_amount` | contract amount in USD |
| `end_from`, `end_to`, `ending_within_days` | the end date window (1 to 1825 days) |
| `has_renewal_options`, `multi_award`, `cooperative` | contract shape |
| `meeting_from`, `meeting_to` | the board approval date |
| `q` | words in the agenda item and description |

`/renewals` takes `within_days` (default 180) plus the same filters, minus the end date ones. `/meetings` and `/agenda-items` refuse to run without at least one filter. A parameter name the API does not know returns 400 `unknown_parameter`, so a typo such as `catgory` fails loudly instead of silently returning everything.

## Pages, iteration and early exit

List methods return a `*Page`:

```go
type Page struct {
	Data  []Record
	Meta  Meta     // Page, PerPage, Total, Pages, Sort
	Links Links    // Self, Next, Prev ("" at the ends)
	Rate  RateInfo // parsed rate limit headers
}
```

JSON pages hold 25 rows unless you ask for more, and 100 is the ceiling. For a full pass, `Iterate` asks for 100 per page and keeps going until `links.next` is empty. Your callback sees one record at a time; return `sdr.ErrStop` to finish early without an error.

```go
seen := 0
err := c.Iterate(ctx, "/suppliers", sdr.Params{"category": "cybersecurity", "min_districts": 5},
	func(r sdr.Record) error {
		seen++
		if seen == 300 {
			return sdr.ErrStop
		}
		return nil
	})
```

The context is checked on every request, so cancelling it stops a long walk between pages. The page parameter caps at 2000, which is 200,000 JSON rows for one filter set; narrow the filter if you hit it.

If you prefer typed structs, `Page.Decode` unmarshals the raw `data` array into anything with JSON tags:

```go
type Renewal struct {
	ID        string   `json:"id"`
	District  string   `json:"district"`
	EndDate   *string  `json:"end_date"`
	DaysToEnd *int     `json:"days_to_end"`
	AmountUSD *float64 `json:"amount_usd"`
	Category  []string `json:"categories"`
}
var rows []Renewal
if err := page.Decode(&rows); err != nil { ... }
```

Pointers are the honest choice for amounts and dates, because many board items do not state them.

## CSV output

Add `format=csv` to any list endpoint and the API answers with `text/csv`, a header row, list fields joined with `|`, an `X-Total-Count` header and a `Link` header for the next page. The client wraps that in three helpers.

`CSV` returns one page as a string. `DownloadCSV` follows `rel="next"` until the end, writes the header once and returns the row count. It asks for 1000 rows per page (the CSV maximum) unless you set `per_page`. `DownloadCSVFile` does the same into `file.part` and renames it into place after the last page, so a reader never sees half a file.

```go
f, _ := os.Create("cyber.csv")
defer f.Close()
n, err := c.DownloadCSV(ctx, "/contracts", sdr.Params{"category": "cybersecurity", "state": "TX"}, f)
```

Row counting uses `encoding/csv`, so quoted fields that contain commas or line breaks are counted correctly. Only the query part of the `Link` URL is reused; the request always goes to the base URL you configured, which means the key is never sent to a host taken from a response. The output follows the common format in [RFC 4180](https://www.rfc-editor.org/rfc/rfc4180) closely enough for spreadsheets, `csvkit` and database `COPY` commands.

## Errors and errors.Is

Every error from the module is an `*Error` (the class called `SchoolDistrictRfpError` in the other language clients). It carries `Status`, `Code`, `Message`, `Param`, `RequestID` and, for 429 answers, `RetryAfter`. Class membership works through sentinels and `errors.Is`:

| Sentinel | Status | Codes |
|---|---|---|
| `ErrAuthentication` | 401, 403 | `missing_api_key`, `invalid_api_key`, `key_revoked`, `key_expired` |
| `ErrInvalidRequest` | 400, 405 | `invalid_parameter`, `unknown_parameter`, `missing_parameter`, `method_not_allowed` |
| `ErrNotFound` | 404 | `not_found` |
| `ErrRateLimit` | 429 | `rate_limited`, `daily_quota_exceeded`, `too_many_failed_attempts` |
| `ErrServer` | 5xx | `internal_error`, `unavailable` |
| `ErrKeyFormat` | none | raised by `New` |
| `ErrNetwork` | none | DNS, TLS, timeouts, cancelled contexts |

```go
rec, err := c.Contract(ctx, "C999999")
var apiErr *sdr.Error
switch {
case errors.Is(err, sdr.ErrNotFound):
	// the ID is gone or mistyped
case errors.Is(err, sdr.ErrInvalidRequest) && errors.As(err, &apiErr):
	log.Printf("bad %s: %s (request %s)", apiErr.Param, apiErr.Message, apiErr.RequestID)
case errors.Is(err, sdr.ErrRateLimit):
	// back off, or stop for the day if Code is daily_quota_exceeded
case err != nil:
	return err
}
_ = rec
```

Network failures keep the transport error underneath, so `errors.Is(err, context.DeadlineExceeded)` still works after a timeout. Quote the `RequestID` when you write to info@alpha-quantum.com about a failed request; it is the fastest way for us to find it.

## Rate limits and response headers

Each key has a per minute limit and a daily request quota. Both are visible in headers on every answer, and `Page.Rate` parses them:

| Header | `RateInfo` field |
|---|---|
| `X-RateLimit-Limit` | `Limit` |
| `X-RateLimit-Remaining` | `Remaining` |
| `X-RateLimit-Reset` (unix time) | `Reset`, plus `ResetTime()` |
| `X-Quota-Requests-Remaining` | `QuotaRemaining` |
| `X-Request-Id` | `RequestID` |

Missing integer headers read as -1. The retry policy follows the semantics of 429 in [RFC 6585](https://www.rfc-editor.org/rfc/rfc6585) and of 503 with `Retry-After` in [RFC 9110](https://www.rfc-editor.org/rfc/rfc9110):

- a 429 with code `rate_limited`, or any 503, waits for `Retry-After` seconds (2 when the header is absent, capped at 60) before the next attempt, and `WithMaxRetries` sets how many attempts follow;
- `daily_quota_exceeded`, `too_many_failed_attempts` and every other 4xx come straight back to you, because waiting a minute will not help;
- the wait honours the context, so a cancelled request does not sleep.

`Usage(ctx, days)` returns the same picture as data: limits, today's requests and rows, recent history and a per endpoint breakdown.

## Worked examples

The `examples/` folder holds three programs you can run with `go run`.

### 1. A weekly renewals file from cron

`examples/renewalscsv` writes every contract in one category that ends inside a window. It uses `signal.NotifyContext` so a `SIGTERM` from systemd or Kubernetes cancels cleanly.

```go
ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
defer stop()
n, err := c.DownloadCSVFile(ctx, "/renewals", sdr.Params{
	"category":    "transportation",
	"within_days": 180,
	"sort":        "end_date",
}, "renewals.csv")
```

```cron
# Monday 06:15, early in the working week
15 6 * * 1  cd /srv/sdr && SCHOOLDISTRICTRFP_API_KEY=... ./renewalscsv -category transportation -days 180 -out /srv/share/renewals.csv
```

Since the data is refreshed weekly, running this more than once a week mostly re-reads the same rows.

### 2. A JSON endpoint inside your own net/http service

`examples/renewalsapi` keeps the key on the server and gives a CRM widget one URL. The request context flows from the incoming `*http.Request` into the API request, so when the browser goes away the upstream request stops too.

```go
http.HandleFunc("/renewals", func(w http.ResponseWriter, r *http.Request) {
	page, err := c.Renewals(r.Context(), sdr.Params{
		"district":    r.URL.Query().Get("leaid"),
		"within_days": 365,
		"per_page":    100,
	})
	if errors.Is(err, sdr.ErrRateLimit) {
		http.Error(w, "try again shortly", http.StatusTooManyRequests)
		return
	}
	if err != nil {
		http.Error(w, "upstream error", http.StatusBadGateway)
		return
	}
	json.NewEncoder(w).Encode(page.Data)
})
```

Map our error classes onto your own status codes rather than passing a 401 through; your users should not see the state of your licence key.

### 3. Briefings for a territory with bounded concurrency

An account executive wants one line per district in a short list of accounts. A buffered channel caps the goroutines at four so the per minute limit is not burned in a burst.

```go
leaids := []string{"4823640", "4825170", "4816230", "4827030"}
sem := make(chan struct{}, 4)
var wg sync.WaitGroup
for _, id := range leaids {
	wg.Add(1)
	go func(id string) {
		defer wg.Done()
		sem <- struct{}{}
		defer func() { <-sem }()
		d, err := c.District(ctx, id)
		if err != nil {
			log.Printf("%s: %v", id, err)
			return
		}
		up, _ := d["upcoming_renewals"].([]any)
		fmt.Printf("%-22v enrollment %-7v next end dates: %d\n", d["name"], d["enrollment"], len(up))
	}(id)
}
wg.Wait()
```

```text
HOUSTON ISD            enrollment 189934  next end dates: 10
KATY ISD               enrollment 92667   next end dates: 10
```

`examples/briefing` prints a fuller version for one district: spending, the contracts that end soonest and recent meetings with contract items.

### 4. Who already sells to a district, from certificates

Form 1295 certificates show which suppliers signed contracts with a Texas district. A short loop groups them by supplier:

```go
count := map[string]int{}
err := c.Iterate(ctx, "/certificates", sdr.Params{"district": "4825170", "from": "2025-09-01"},
	func(r sdr.Record) error {
		if s, ok := r["supplier"].(map[string]any); ok {
			count[fmt.Sprint(s["name"])]++
		}
		return nil
	})
```

```text
█████ Inc.          38
█████ LLC           21
[company]           12
```

The certificate form itself is described by the Texas Ethics Commission; the `source` field on each record names the certificate number so you can look it up there.

## Testing code that uses the client

Point the client at an `httptest.Server` with `WithBaseURL`. Nothing else needs mocking, and your tests stay offline.

```go
srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("X-API-Key") == "" {
		w.WriteHeader(401)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	io.WriteString(w, `{"data":[{"id":"C000001","district":"KATY ISD"}],"meta":{"page":1,"per_page":25,"total":1,"pages":1,"sort":"-meeting_date"},"links":{"self":"x","next":null,"prev":null}}`)
}))
defer srv.Close()
c, _ := sdr.New("sdr_live_"+strings.Repeat("x", 32), sdr.WithBaseURL(srv.URL+"/api/v1"))
```

The module's own suite in `client_test.go` does the same with the masked fixtures in `testdata/`. It covers key checks, query encoding, both CSV helpers across two pages, every error class and the retry rules. Run it with `go test ./...`.

## FAQ

### Does the client work with Go modules proxies and vendoring?

Yes. It is a normal module with no dependencies, so `GOPROXY`, `GOFLAGS=-mod=vendor` and air-gapped builds behave as for any standard library code.

### Which Go versions are supported?

Go 1.19 and newer. We use `t.Setenv` and `csv.Reader.InputOffset` from that release, and nothing from later versions, so older CI images keep working.

### Can one Client be shared across goroutines?

Yes, and it should be. It holds no per-request state, and sharing it reuses keep-alive connections through one `http.Transport`.

### How do we get an API key?

Through the quote form on the site, as part of a data licence. The key arrives with its own limits, which `Usage` reports.

### Why is a district ID a string and not an int?

Because NCES IDs carry leading zeros in some states. Keep `leaid` as a string end to end and joins with federal files stay correct.

### What should we do when `QuotaRemaining` gets low?

Fetch with `DownloadCSV` at 1000 rows per request instead of JSON at 100, and cache answers for the week, since the data changes weekly. If the quota is still short, ask about a larger plan.

### Do Form 1295 certificates cover states other than Texas?

No. The certificate is a Texas filing, and the contract item set is Texas boards too. Meetings and agenda items cover 43 states, and district profiles cover every US district in the federal data.

### Is there an async or streaming variant?

Go does not need one. Run calls in goroutines, use `Iterate` for back pressure, and cancel through the context. `DownloadCSV` writes page by page to any `io.Writer`, including a pipe or an HTTP response.

## Links

- API documentation: [SchoolDistrictRFP.com API reference](https://www.schooldistrictrfp.com/api/)
- Go reference: [pkg.go.dev](https://pkg.go.dev/github.com/explainableaixai/schooldistrictrfp-go)
- Source and issues: [github.com/explainableaixai/schooldistrictrfp-go](https://github.com/explainableaixai/schooldistrictrfp-go)
- Contact: info@alpha-quantum.com

## License

The module ships under the MIT license; read `LICENSE` in the repository root for the wording.
