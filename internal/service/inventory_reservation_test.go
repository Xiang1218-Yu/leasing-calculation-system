package service

import (
	"errors"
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

// TestCreateMaintainsInventoryIntegrity 同时覆盖并发预占与建单落盘失败后的库存回补。
func TestCreateMaintainsInventoryIntegrity(t *testing.T) {
	t.Run("concurrent oversell is rejected", func(t *testing.T) {
		previous := runtime.GOMAXPROCS(32)
		defer runtime.GOMAXPROCS(previous)

		st := newReservationStore(t)
		c := NewContainer(st, fixedClock{now: time.Date(2026, 8, 19, 0, 0, 0, 0, time.UTC)}, NewIDGen(0))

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
				_, err := c.Rental.Create(reservationCreateInput())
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
			t.Fatalf("concurrent inventory must allow exactly one rental, got successes=%d stock=%d", succeeded, product.Stock)
		}
	})

	t.Run("rental write failure restores reserved stock", func(t *testing.T) {
		st := newReservationStore(t)
		failing := failRentalWriteStore{JSONFileStore: st}
		rental := newRentalService(failing, NewIDGen(0), fixedClock{now: time.Date(2026, 8, 19, 0, 0, 0, 0, time.UTC)}, nil)

		if _, err := rental.Create(reservationCreateInput()); err == nil {
			t.Fatal("Create must return the injected rental write error")
		}
		product, err := NewProductService(st, NewIDGen(100)).Get("P000001")
		if err != nil {
			t.Fatal(err)
		}
		if product.Stock != 1 {
			t.Fatalf("rental write failure must restore reserved stock, got stock=%d", product.Stock)
		}
		rentals, err := st.List("rentals")
		if err != nil {
			t.Fatal(err)
		}
		if len(rentals) != 0 {
			t.Fatalf("rental write failure must not persist a rental, got rentals=%d", len(rentals))
		}
	})
}

type failRentalWriteStore struct {
	*store.JSONFileStore
}

func (s failRentalWriteStore) Upsert(collection string, row map[string]any) error {
	if collection == "rentals" {
		return errors.New("injected rental write failure")
	}
	return s.JSONFileStore.Upsert(collection, row)
}

func newReservationStore(t *testing.T) *store.JSONFileStore {
	t.Helper()
	st, err := store.New(filepath.Join(t.TempDir(), "leasing.json"))
	if err != nil {
		t.Fatal(err)
	}
	seedReservationFixture(t, st)
	return st
}

func reservationCreateInput() CreateRentalInput {
	return CreateRentalInput{
		UserID:    "U000001",
		StartDate: "2026-08-19",
		DueDate:   "2026-08-20",
		Lines:     []domain.RentalLine{{ProductID: "P000001", Quantity: 1}},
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
