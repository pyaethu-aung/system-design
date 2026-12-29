package route

import (
	"encoding/json"
	"net/http"
)

// GET is the example from the Next.js article.
func GET(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]string{"message": "Hello from Go!"})
}
