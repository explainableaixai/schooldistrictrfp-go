# Changelog

All notable changes to `github.com/explainableaixai/schooldistrictrfp-go` are listed here.

## 1.0.0

First release.

- `New(key, opts...)` with the key from the argument or `SCHOOLDISTRICTRFP_API_KEY`, checked against `^sdr_[A-Za-z0-9_]{20,80}$` before any request. Options: `WithBaseURL`, `WithTimeout` (default 30 s), `WithUserAgent`, `WithMaxRetries` (default 2), `WithHTTPClient`.
- Context-aware methods for every v1 endpoint: `Index`, `Districts`, `District`, `DistrictContracts`, `Contracts`, `Contract`, `Renewals`, `Certificates`, `Certificate`, `Suppliers`, `Supplier`, `SupplierContracts`, `Categories`, `Meetings`, `Meeting`, `AgendaItems`, `Usage`.
- `Params` query encoding (nil dropped, booleans as `true`/`false`, slices joined with commas, `time.Time` as `YYYY-MM-DD`); path IDs escaped.
- `Page` with `Data`, `Meta`, `Links`, `Rate` (rate limit headers) and `Decode` into your own structs.
- `Iterate` over every page, `CSV` for one page, `DownloadCSV` and `DownloadCSVFile` for all pages with the header written once.
- Retries on 429 `rate_limited` and 503 with `Retry-After` (capped at 60 s); no retry on `daily_quota_exceeded`.
- `*Error` with `ErrAuthentication`, `ErrInvalidRequest`, `ErrNotFound`, `ErrRateLimit`, `ErrServer`, `ErrKeyFormat` and `ErrNetwork` for `errors.Is`.
- Standard library only, Go 1.19+.
