package service

import (
	"path/filepath"
	"runtime"
	"sync"
	"testing"
	"time"

	"github.com/tog/leasing-calculation-system/internal/domain"
	"github.com/tog/leasing-calculation-system/internal/store"
)

type fixedClock struct{ now time.Time }

func (c fixedClock) Now() time.Time { return c.now }

func TestCreateRejectsConcurrentOversell(t *testing.T) {
	previous := runtime.GOMAXPROCS(32)
	defer runtime.GOMAXPROCS(previous)

	st, err := store.New(filepath.Join(t.TempDir(), "leasing.json"))
	if err != nil {
		t.Fatal(err)
	}
	c := NewContainer(st, fixedClock{now: time.Date(2026, 8, 19, 0, 0, 0, 0, time.UTC)}, NewIDGen(0))
	seedReservationFixture(t, st)

	const callers = 32
	start := make(chan struct{})
	results := make(chan error, callers)
	var ready sync.WaitGroup
	var done sync.WaitGroup
	ready.Add(callers)
	done.Add(callers)
	for i := 0; i < callers; i++ {
		go func() {
			defer done.Done()
			ready.Done()
			<-start
			_, err := c.Rental.Create(CreateRentalInput{
				UserID:    "U000001",
				StartDate: "2026-08-19",
				DueDate:   "2026-08-20",
				Lines:     []domain.RentalLine{{ProductID: "P000001", Quantity: 1}},
			})
			results <- err
		}()
	}
	ready.Wait()
	close(start)
	done.Wait()
	close(results)

	succeeded := 0
	for err := range results {
		if err == nil {
			succeeded++
		}
	}
	product, err := c.Product.Get("P000001")
	if err != nil {
		t.Fatal(err)
	}
	if succeeded != 1 || product.Stock != 0 {
		t.Fatalf("stock=1 must allow exactly one rental, got successes=%d stock=%d", succeeded, product.Stock)
	}
}

func seedReservationFixture(t *testing.T, st *store.JSONFileStore) {
	t.Helper()
	for _, value := range []any{
		domain.User{ID: "U000001", Name: "并发租户"},
		domain.Product{ID: "P000001", Name: "唯一帐篷", Type: domain.ProductTypeTent, Value: "800.00", DailyRent: "50.00", Stock: 1},
	} {
		row, err := rowOf(value)
		if err != nil {
			t.Fatal(err)
		}
		collection := "users"
		if _, ok := value.(domain.Product); ok {
			collection = "products"
		}
		if err := st.Upsert(collection, row); err != nil {
			t.Fatal(err)
		}
	}
}
