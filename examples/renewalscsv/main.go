// Command renewalscsv writes every contract in one category that ends in
// the next N days to a CSV file. Run it from cron once a week:
//
//	SCHOOLDISTRICTRFP_API_KEY=... go run ./examples/renewalscsv -category transportation -days 180 -out renewals.csv
package main

import (
	"context"
	"flag"
	"log"
	"os/signal"
	"syscall"
	"time"

	sdr "github.com/explainableaixai/schooldistrictrfp-go"
)

func main() {
	category := flag.String("category", "transportation", "category id, or a comma list")
	days := flag.Int("days", 180, "contracts ending within this many days (1 to 1825)")
	out := flag.String("out", "renewals.csv", "output file")
	flag.Parse()

	c, err := sdr.New("")
	if err != nil {
		log.Fatal(err)
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()

	n, err := c.DownloadCSVFile(ctx, "/renewals", sdr.Params{
		"category":    *category,
		"within_days": *days,
		"sort":        "end_date",
	}, *out)
	if err != nil {
		log.Fatal(err)
	}
	log.Printf("%d contracts written to %s", n, *out)
}
