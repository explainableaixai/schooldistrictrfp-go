package schooldistrictrfp_test

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"

	sdr "github.com/explainableaixai/schooldistrictrfp-go"
)

func ExampleNew() {
	_, err := sdr.New("not-a-key")
	fmt.Println(errors.Is(err, sdr.ErrKeyFormat))
	// Output: true
}

func ExampleParams_Values() {
	q, _ := sdr.Params{
		"category":            []string{"transportation", "food-nutrition"},
		"has_renewal_options": true,
		"supplier_name":       nil,
		"ending_within_days":  120,
	}.Values()
	fmt.Println(q.Encode())
	// Output: category=transportation%2Cfood-nutrition&ending_within_days=120&has_renewal_options=true
}

func ExampleClient_Iterate() {
	c, err := sdr.New(os.Getenv(sdr.KeyEnv))
	if err != nil {
		return // no key in this environment
	}
	err = c.Iterate(context.Background(), "/renewals", sdr.Params{"within_days": 90, "state": "TX"},
		func(r sdr.Record) error {
			fmt.Println(r["district"], r["end_date"])
			return nil
		})
	if err != nil {
		log.Fatal(err)
	}
}
