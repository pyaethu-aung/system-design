// Package route must do the same work as ../../../ts/db/orders/route.ts.
package route

import (
	"context"
	"encoding/json"
	"log"
	"net/http"
	"strconv"

	"github.com/jackc/pgx/v5"

	"github.com/pyaethu-aung/system-design/nextjs-go-routes/web/internal/db"
	"github.com/pyaethu-aung/system-design/nextjs-go-routes/web/internal/orders"
)

const (
	latest = `
		SELECT o.id, count(*)::int AS items, sum(i.quantity * i.cents)::int AS cents
		FROM (SELECT id FROM orders WHERE customer = $1 ORDER BY id DESC LIMIT 20) o
		JOIN order_items i ON i.order_id = o.id
		GROUP BY o.id
		ORDER BY o.id DESC`
	addOrder = `INSERT INTO orders (customer) VALUES ($1) RETURNING id`
	addItems = `
		INSERT INTO order_items (order_id, sku, quantity, cents)
		SELECT $1, * FROM unnest($2::text[], $3::int[], $4::int[])`
)

type row struct {
	ID    int32 `json:"id"`
	Items int32 `json:"items"`
	Cents int32 `json:"cents"`
}

type newOrder struct {
	Customer int32         `json:"customer"`
	Items    []orders.Item `json:"items"`
}

// GET returns the latest 20 orders of one customer.
func GET(w http.ResponseWriter, r *http.Request) {
	customer, err := strconv.ParseInt(r.URL.Query().Get("customer"), 10, 32)
	if err != nil || customer < 1 {
		http.Error(w, `{"error":"customer must be a number from 1"}`, http.StatusBadRequest)
		return
	}
	list, err := find(r.Context(), int32(customer))
	if err != nil {
		failed(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(list)
}

func find(ctx context.Context, customer int32) ([]row, error) {
	pool, err := db.Pool()
	if err != nil {
		return nil, err
	}
	rows, err := pool.Query(ctx, latest, customer)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[row])
}

// POST adds one order and its items.
func POST(w http.ResponseWriter, r *http.Request) {
	var order newOrder
	if err := json.NewDecoder(r.Body).Decode(&order); err != nil || order.Customer < 1 || len(order.Items) == 0 || !orders.ValidItems(order.Items) {
		http.Error(w, `{"error":"body must be an order with items"}`, http.StatusBadRequest)
		return
	}
	id, err := add(r.Context(), order)
	if err != nil {
		failed(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(map[string]int32{"id": id})
}

func add(ctx context.Context, order newOrder) (id int32, err error) {
	pool, err := db.Pool()
	if err != nil {
		return 0, err
	}
	var skus []string
	var quantities, cents []int
	for _, it := range order.Items {
		skus = append(skus, it.SKU)
		quantities = append(quantities, it.Quantity)
		cents = append(cents, it.Cents)
	}
	err = pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, addOrder, order.Customer).Scan(&id); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, addItems, id, skus, quantities, cents)
		return err
	})
	return id, err
}

func failed(w http.ResponseWriter, err error) {
	log.Print(err)
	http.Error(w, `{"error":"database error"}`, http.StatusInternalServerError)
}
