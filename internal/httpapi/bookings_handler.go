package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
)

// handleBookings returns the bookings for a customer (filter is required).
// GET /bookings?customer=<name>
func handleBookings(d Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		customer := strings.TrimSpace(r.URL.Query().Get("customer"))
		if customer == "" {
			http.Error(w, "customer query parameter is required", http.StatusBadRequest)
			return
		}
		bookings, err := d.BookingRepo.ListByCustomer(r.Context(), customer)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"customer": customer,
			"bookings": bookings,
		})
	}
}
