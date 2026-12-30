package route

import (
	"encoding/json"
	"net/http"

	"github.com/pyaethu-aung/system-design/nextjs-go-routes/web/internal/orders"
)

func POST(w http.ResponseWriter, r *http.Request) {
	var list []orders.Order
	if err := json.NewDecoder(r.Body).Decode(&list); err != nil || !orders.Valid(list) {
		http.Error(w, `{"error":"body must be a list of orders"}`, http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(orders.Report(list))
}
