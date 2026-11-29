package schooldistrictrfp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/csv"
	"errors"
	"io"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
)

// Index returns the API index (name, version, endpoints, counts).
func (c *Client) Index(ctx context.Context) (Record, error) {
	return c.one(ctx, "/", nil)
}

// Districts lists US school districts. Filters: q, state,
// min_enrollment, max_enrollment, has_contracts, has_agendas, sort, page,
// per_page.
func (c *Client) Districts(ctx context.Context, p Params) (*Page, error) {
	return c.page(ctx, "/districts", p)
}

// District returns one district by its 7-digit NCES ID with
// top_suppliers, top_categories, upcoming_renewals, recent_contracts,
// recent_meetings and links.
func (c *Client) District(ctx context.Context, leaid string) (Record, error) {
	id, err := escapeID(leaid)
	if err != nil {
		return nil, err
	}
	return c.one(ctx, "/districts/"+id, nil)
}

// DistrictContracts lists one district's contract items. Every contract
// filter works except state, district and district_name.
func (c *Client) DistrictContracts(ctx context.Context, leaid string, p Params) (*Page, error) {
	id, err := escapeID(leaid)
	if err != nil {
		return nil, err
	}
	return c.page(ctx, "/districts/"+id+"/contracts", p)
}

// Contracts lists contract items approved by Texas school boards.
func (c *Client) Contracts(ctx context.Context, p Params) (*Page, error) {
	return c.page(ctx, "/contracts", p)
}

// Contract returns one contract item by ID (for example C001819).
func (c *Client) Contract(ctx context.Context, id string) (Record, error) {
	e, err := escapeID(id)
	if err != nil {
		return nil, err
	}
	return c.one(ctx, "/contracts/"+e, nil)
}

// Renewals lists contracts whose end date falls within within_days
// (1 to 1825, server default 180), sorted by end_date.
func (c *Client) Renewals(ctx context.Context, p Params) (*Page, error) {
	return c.page(ctx, "/renewals", p)
}

// Certificates lists Texas Form 1295 certificates filed for school
// district contracts.
func (c *Client) Certificates(ctx context.Context, p Params) (*Page, error) {
	return c.page(ctx, "/certificates", p)
}

// Certificate returns one certificate by number (for example 2026-1457357).
func (c *Client) Certificate(ctx context.Context, id string) (Record, error) {
	e, err := escapeID(id)
	if err != nil {
		return nil, err
	}
	return c.one(ctx, "/certificates/"+e, nil)
}

// Suppliers lists suppliers seen in contracts and certificates.
func (c *Client) Suppliers(ctx context.Context, p Params) (*Page, error) {
	return c.page(ctx, "/suppliers", p)
}

// Supplier returns one supplier with districts_served,
// upcoming_end_dates, recent_contracts, recent_certificates and links.
func (c *Client) Supplier(ctx context.Context, id string) (Record, error) {
	e, err := escapeID(id)
	if err != nil {
		return nil, err
	}
	return c.one(ctx, "/suppliers/"+e, nil)
}

// SupplierContracts lists one supplier's contract items. Every contract
// filter works except supplier and supplier_name.
func (c *Client) SupplierContracts(ctx context.Context, id string, p Params) (*Page, error) {
	e, err := escapeID(id)
	if err != nil {
		return nil, err
	}
	return c.page(ctx, "/suppliers/"+e+"/contracts", p)
}

// Categories lists the 23 categories with contract and certificate counts.
func (c *Client) Categories(ctx context.Context) (*Page, error) {
	return c.page(ctx, "/categories", nil)
}

// Meetings lists board meetings. The API needs at least one filter.
func (c *Client) Meetings(ctx context.Context, p Params) (*Page, error) {
	return c.page(ctx, "/meetings", p)
}

// Meeting returns one meeting (for example M0010694) with its agenda items
// in order and the contract items approved at it.
func (c *Client) Meeting(ctx context.Context, id string) (Record, error) {
	e, err := escapeID(id)
	if err != nil {
		return nil, err
	}
	return c.one(ctx, "/meetings/"+e, nil)
}

// AgendaItems lists agenda items. The API needs at least one filter; q
// matches when all its words appear.
func (c *Client) AgendaItems(ctx context.Context, p Params) (*Page, error) {
	return c.page(ctx, "/agenda-items", p)
}

// Usage returns usage for the calling key. days 1 to 90; 0 uses the
// server default.
func (c *Client) Usage(ctx context.Context, days int) (Record, error) {
	q := url.Values{}
	if days > 0 {
		q.Set("days", strconv.Itoa(days))
	}
	return c.one(ctx, "/usage", q)
}

// ErrStop can be returned from an Iterate callback to end the loop early.
// Iterate then returns nil.
var ErrStop = errors.New("schooldistrictrfp: stop iteration")

// Iterate walks every page of a list path ("/renewals",
// "/districts/4825170/contracts", ...) with per_page 100 unless p sets it,
// and calls fn for each record until links.next is empty. Return ErrStop
// from fn to finish early.
func (c *Client) Iterate(ctx context.Context, path string, p Params, fn func(Record) error) error {
	pp := p.with()
	if _, ok := pp["per_page"]; !ok {
		pp["per_page"] = 100
	}
	pageNo := 1
	if v, ok := pp["page"]; ok {
		if s, ok2, _ := encodeValue(v); ok2 {
			if n, err := strconv.Atoi(s); err == nil && n > 0 {
				pageNo = n
			}
		}
	}
	for {
		pp["page"] = pageNo
		pg, err := c.page(ctx, path, pp)
		if err != nil {
			return err
		}
		for _, r := range pg.Data {
			if err := fn(r); err != nil {
				if errors.Is(err, ErrStop) {
					return nil
				}
				return err
			}
		}
		if !pg.HasNext() || len(pg.Data) == 0 {
			return nil
		}
		pageNo++
	}
}

// CSV returns one page of a list path as CSV text (format=csv).
func (c *Client) CSV(ctx context.Context, path string, p Params) (string, error) {
	q, err := p.with("format", "csv").Values()
	if err != nil {
		return "", err
	}
	r, err := c.get(ctx, path, q, "text/csv")
	if err != nil {
		return "", err
	}
	return string(r.body), nil
}

// DownloadCSV writes every page of a list path to w as one CSV document:
// the header row once, then the rows of each page, following the Link
// rel="next" header. per_page defaults to 1000 (the CSV maximum). It
// returns the number of data rows written.
func (c *Client) DownloadCSV(ctx context.Context, path string, p Params, w io.Writer) (int, error) {
	pp := p.with("format", "csv")
	if _, ok := pp["per_page"]; !ok {
		pp["per_page"] = 1000
	}
	q, err := pp.Values()
	if err != nil {
		return 0, err
	}
	bw := bufio.NewWriter(w)
	rows := 0
	first := true
	for {
		r, err := c.get(ctx, path, q, "text/csv")
		if err != nil {
			return rows, err
		}
		header, n, err := splitCSV(r.body)
		if err != nil {
			return rows, &Error{Status: r.status, Code: "invalid_csv", Message: err.Error(), kind: ErrServer, cause: err}
		}
		if first {
			bw.Write(r.body[:header])
			first = false
		}
		body := r.body[header:]
		if len(body) > 0 {
			bw.Write(body)
			if body[len(body)-1] != '\n' {
				bw.WriteByte('\n')
			}
		}
		rows += n
		next := nextLink(r.header.Get("Link"))
		if next == "" || n == 0 {
			break
		}
		// Only the query of the next link is used; the request always goes
		// to the configured base URL, so the key never leaves that host.
		nu, err := url.Parse(next)
		if err != nil {
			break
		}
		if q, err = url.ParseQuery(nu.RawQuery); err != nil {
			break
		}
	}
	if err := bw.Flush(); err != nil {
		return rows, networkError(err)
	}
	return rows, nil
}

// DownloadCSVFile is DownloadCSV into a file. It writes to file+".part" and
// renames it into place once every page has arrived.
func (c *Client) DownloadCSVFile(ctx context.Context, path string, p Params, file string) (int, error) {
	tmp, err := os.Create(file + ".part")
	if err != nil {
		return 0, networkError(err)
	}
	n, err := c.DownloadCSV(ctx, path, p, tmp)
	if cerr := tmp.Close(); err == nil && cerr != nil {
		err = networkError(cerr)
	}
	if err != nil {
		return n, err
	}
	if err := os.Rename(tmp.Name(), file); err != nil {
		return n, networkError(err)
	}
	return n, nil
}

// splitCSV returns the byte length of the header record (newline
// included) and the number of data records. Quoted fields with line breaks
// are handled by encoding/csv.
func splitCSV(body []byte) (int, int, error) {
	if len(bytes.TrimSpace(body)) == 0 {
		return len(body), 0, nil
	}
	cr := csv.NewReader(bytes.NewReader(body))
	cr.FieldsPerRecord = -1
	cr.LazyQuotes = true
	if _, err := cr.Read(); err != nil {
		return 0, 0, err
	}
	header := int(cr.InputOffset())
	n := 0
	for {
		_, err := cr.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return 0, 0, err
		}
		n++
	}
	return header, n, nil
}

// nextLink extracts the rel="next" URL from a Link header. URLs may hold
// commas (comma lists in filters), so the header is split on <...> parts.
func nextLink(h string) string {
	for _, m := range linkRe.FindAllStringSubmatch(h, -1) {
		for _, s := range strings.Split(m[2], ";") {
			s = strings.ReplaceAll(strings.TrimSpace(s), " ", "")
			if strings.EqualFold(s, `rel="next"`) || strings.EqualFold(s, "rel=next") {
				return strings.TrimSpace(m[1])
			}
		}
	}
	return ""
}

var linkRe = regexp.MustCompile(`<([^>]*)>([^<]*)`)
