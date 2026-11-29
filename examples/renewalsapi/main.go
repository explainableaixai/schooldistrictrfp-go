// Command renewalsapi serves a small internal JSON endpoint for a CRM or
// dashboard: GET /renewals?leaid=4823640 returns that district's contracts
// ending in the next 365 days. The API key stays on the server.
//
//	go run ./examples/renewalsapi -addr :8080
package main

import (
	"encoding/json"
	"errors"
	"flag"
	"log"
	"net/http"
	"time"

	sdr "github.com/explainableaixai/schooldistrictrfp-go"
)

func main() {
	addr := flag.String("addr", "127.0.0.1:8080", "listen address")
	flag.Parse()

	c, err := sdr.New("", sdr.WithTimeout(15*time.Second))
	if err != nil {
		log.Fatal(err)
	}

	http.HandleFunc("/renewals", func(w http.ResponseWriter, r *http.Request) {
		leaid := r.URL.Query().Get("leaid")
		if leaid == "" {
			http.Error(w, "leaid is required", http.StatusBadRequest)
			return
		}
		page, err := c.Renewals(r.Context(), sdr.Params{
			"district":    leaid,
			"within_days": 365,
			"per_page":    100,
		})
		switch {
		case errors.Is(err, sdr.ErrInvalidRequest):
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		case errors.Is(err, sdr.ErrRateLimit):
			w.Header().Set("Retry-After", "60")
			http.Error(w, "upstream limit reached", http.StatusTooManyRequests)
			return
		case err != nil:
			http.Error(w, "upstream error", http.StatusBadGateway)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"total": page.Meta.Total, "contracts": page.Data})
	})
	log.Printf("listening on %s", *addr)
	log.Fatal(http.ListenAndServe(*addr, nil))
}
