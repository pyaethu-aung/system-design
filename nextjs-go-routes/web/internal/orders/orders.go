// Package orders is the work that the Go routes share. It must do the same as
// ../../lib/orders.ts.
package orders

import (
	"cmp"
	"math"
	"slices"
)

// Order is one order in the request body.
type Order struct {
	ID       string `json:"id"`
	Customer string `json:"customer"`
	Items    []Item `json:"items"`
}

// Item is one line of an order.
type Item struct {
	SKU      string `json:"sku"`
	Quantity int    `json:"quantity"`
	Cents    int    `json:"cents"`
}

type customer struct {
	Customer string `json:"customer"`
	Orders   int    `json:"orders"`
	Cents    int    `json:"cents"`
}

// Summary is the response.
type Summary struct {
	Orders    int         `json:"orders"`
	Customers int         `json:"customers"`
	Revenue   int         `json:"revenue"`
	P50       int         `json:"p50"`
	P95       int         `json:"p95"`
	P99       int         `json:"p99"`
	Top       []*customer `json:"top"`
}

const top = 10

// Valid reports whether the body was a list of orders. JSON decoding leaves a
// missing or null list as nil.
func Valid(orders []Order) bool {
	return orders != nil && !slices.ContainsFunc(orders, func(o Order) bool {
		return o.Customer == "" || !ValidItems(o.Items)
	})
}

// ValidItems checks each item, and that the total of the order fits in the int
// columns and sums of the database.
func ValidItems(items []Item) bool {
	total := 0
	for _, it := range items {
		if it.SKU == "" || it.Quantity < 1 || it.Quantity > math.MaxInt32 || it.Cents < 0 || it.Cents > math.MaxInt32 {
			return false
		}
		total += it.Quantity * it.Cents
		if total > math.MaxInt32 {
			return false
		}
	}
	return items != nil
}

// Report sums up the orders per customer.
func Report(orders []Order) Summary {
	byCustomer := make(map[string]*customer)
	var totals []int
	revenue := 0

	for _, o := range orders {
		cents := 0
		for _, it := range o.Items {
			cents += it.Quantity * it.Cents
		}
		totals = append(totals, cents)
		revenue += cents

		c := byCustomer[o.Customer]
		if c == nil {
			c = &customer{Customer: o.Customer}
			byCustomer[o.Customer] = c
		}
		c.Orders++
		c.Cents += cents
	}

	slices.Sort(totals)
	customers := make([]*customer, 0, len(byCustomer))
	for _, c := range byCustomer {
		customers = append(customers, c)
	}
	slices.SortFunc(customers, func(a, b *customer) int {
		return cmp.Or(cmp.Compare(b.Cents, a.Cents), cmp.Compare(a.Customer, b.Customer))
	})

	return Summary{
		Orders:    len(orders),
		Customers: len(customers),
		Revenue:   revenue,
		P50:       percentile(totals, 50),
		P95:       percentile(totals, 95),
		P99:       percentile(totals, 99),
		Top:       customers[:min(top, len(customers))],
	}
}

func percentile(sorted []int, p int) int {
	if len(sorted) == 0 {
		return 0
	}
	return sorted[(len(sorted)-1)*p/100]
}
