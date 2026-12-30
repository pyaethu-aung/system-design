// Package route must do the same work as ../../../ts/db/report/route.ts.
package route

import (
	"context"
	"encoding/json"
	"log"
	"net/http"
	"strconv"

	"github.com/pyaethu-aung/system-design/nextjs-go-routes/web/internal/db"
	"github.com/pyaethu-aung/system-design/nextjs-go-routes/web/internal/orders"
)

const recent = `
	SELECT o.id, o.customer, i.sku, i.quantity, i.cents
	FROM (SELECT id, customer FROM orders ORDER BY id DESC LIMIT 1000) o
	JOIN order_items i ON i.order_id = o.id
	ORDER BY o.id DESC`

// GET sums up the latest 1,000 orders per customer.
func GET(w http.ResponseWriter, r *http.Request) {
	list, err := load(r.Context())
	if err != nil {
		log.Print(err)
		http.Error(w, `{"error":"database error"}`, http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(orders.Report(list))
}

// load turns one row per item into one order with a list of items.
func load(ctx context.Context) ([]orders.Order, error) {
	pool, err := db.Pool()
	if err != nil {
		return nil, err
	}
	rows, err := pool.Query(ctx, recent)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var list []orders.Order
	last := 0
	for rows.Next() {
		var id, customer int
		var it orders.Item
		if err := rows.Scan(&id, &customer, &it.SKU, &it.Quantity, &it.Cents); err != nil {
			return nil, err
		}
		if id != last {
			list = append(list, orders.Order{ID: "order-" + strconv.Itoa(id), Customer: "customer-" + strconv.Itoa(customer)})
			last = id
		}
		o := &list[len(list)-1]
		o.Items = append(o.Items, it)
	}
	return list, rows.Err()
}
