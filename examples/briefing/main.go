// Command briefing prints a one-screen account briefing for a district:
// size, spending, the next contract end dates and recent board meetings.
//
//	go run ./examples/briefing -leaid 4825170
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"time"

	sdr "github.com/explainableaixai/schooldistrictrfp-go"
)

func main() {
	leaid := flag.String("leaid", "4825170", "7-digit NCES district ID")
	flag.Parse()

	c, err := sdr.New("")
	if err != nil {
		log.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	d, err := c.District(ctx, *leaid)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Printf("%v (%v), enrollment %v, %v spending $%.0f\n",
		d["name"], d["state"], d["enrollment"], d["spending_year"], d["total_expenditure_usd"])

	fmt.Println("\nNext contract end dates:")
	if list, ok := d["upcoming_renewals"].([]any); ok {
		for _, x := range list {
			r := x.(map[string]any)
			fmt.Printf("  %v  %-12v  %v\n", r["end_date"], r["amount_text"], r["categories"])
		}
	}

	m, err := c.Meetings(ctx, sdr.Params{"district": *leaid, "has_contract_items": true, "per_page": 5})
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println("\nRecent meetings with contract items:")
	for _, r := range m.Data {
		fmt.Printf("  %v  %v agenda items, %v contract items\n", r["date"], r["agenda_items"], r["contract_items"])
	}
	fmt.Printf("\n%d requests left today\n", m.Rate.QuotaRemaining)
}
