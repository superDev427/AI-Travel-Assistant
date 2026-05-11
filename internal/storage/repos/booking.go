package repos

import (
	"context"
	"database/sql"
	"time"

	"github.com/xm/travel-assistant/internal/domain"
)

// BookingRepo persists confirmed trips. The local row is the source of truth
// for "booked" per the assignment.
type BookingRepo struct {
	db *sql.DB
}

func NewBookingRepo(db *sql.DB) *BookingRepo { return &BookingRepo{db: db} }

func (r *BookingRepo) Create(ctx context.Context, b *domain.Booking) error {
	now := time.Now().UTC().Format(time.RFC3339)
	b.CreatedAt = parseTime(now)
	_, err := r.db.ExecContext(ctx, `
		INSERT INTO bookings (id, customer_name, start_date, end_date, destination,
		                     flight_number, hotel_name, supplier_confirmation_mock, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		b.ID, b.CustomerName, b.StartDate, b.EndDate, b.Destination,
		b.FlightNumber, b.HotelName, b.SupplierConfirmationMock, now,
	)
	return err
}

// ListByCustomer returns bookings whose customer_name matches (case-insensitive).
func (r *BookingRepo) ListByCustomer(ctx context.Context, customerName string) ([]domain.Booking, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT id, customer_name, start_date, end_date, destination,
		       flight_number, hotel_name, supplier_confirmation_mock, created_at
		FROM bookings
		WHERE LOWER(customer_name) = LOWER(?)
		ORDER BY created_at DESC`, customerName)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []domain.Booking
	for rows.Next() {
		var b domain.Booking
		var createdAt string
		if err := rows.Scan(&b.ID, &b.CustomerName, &b.StartDate, &b.EndDate, &b.Destination,
			&b.FlightNumber, &b.HotelName, &b.SupplierConfirmationMock, &createdAt); err != nil {
			return nil, err
		}
		b.CreatedAt = parseTime(createdAt)
		out = append(out, b)
	}
	return out, rows.Err()
}
