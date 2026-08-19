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

type overdueFixedClock struct{ now time.Time }

func (c overdueFixedClock) Now() time.Time { return c.now }

func TestCheckOverdueKeepsSingleFineForConcurrentChecks(t *testing.T) {
	previous := runtime.GOMAXPROCS(32)
	defer runtime.GOMAXPROCS(previous)

	st, err := store.New(filepath.Join(t.TempDir(), "leasing.json"))
	if err != nil {
		t.Fatal(err)
	}
	c := NewContainer(st, overdueFixedClock{now: time.Date(2026, 8, 21, 0, 0, 0, 0, time.UTC)}, NewIDGen(0))
	seedOverdueFixture(t, st)

	const callers = 32
	start := make(chan struct{})
	var ready sync.WaitGroup
	var done sync.WaitGroup
	ready.Add(callers)
	done.Add(callers)
	errs := make(chan error, callers)
	for i := 0; i < callers; i++ {
		go func() {
			defer done.Done()
			ready.Done()
			<-start
			_, _, err := c.Rental.CheckOverdue("R000001", "2026-08-21")
			errs <- err
		}()
	}
	ready.Wait()
	close(start)
	done.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}

	fines, err := c.Fine.List()
	if err != nil {
		t.Fatal(err)
	}
	matching := 0
	for _, fine := range fines {
		if fine.RentalID == "R000001" && fine.Status != domain.FineStatusVoid {
			matching++
		}
	}
	rental, err := c.Rental.Get("R000001")
	if err != nil {
		t.Fatal(err)
	}
	if matching != 1 || rental.OverageFineID == "" {
		t.Fatalf("concurrent overdue checks must retain one linked fine, got fines=%d linked=%q", matching, rental.OverageFineID)
	}
}

func seedOverdueFixture(t *testing.T, st *store.JSONFileStore) {
	t.Helper()
	for collection, value := range map[string]any{
		"users": domain.User{ID: "U000001", Name: "逾期租户"},
		"rentals": domain.Rental{
			ID: "R000001", UserID: "U000001", Lines: []domain.RentalLine{{ProductID: "P000001", Quantity: 1}},
			Deposit: "200.00", DepositPaid: "200.00", DepositRefunded: "0.00", DailyRent: "20.00",
			Status: domain.RentalStatusActive, StartDate: "2026-08-18", DueDate: "2026-08-18", CreatedAt: "2026-08-18",
		},
	} {
		row, err := rowOf(value)
		if err != nil {
			t.Fatal(err)
		}
		if err := st.Upsert(collection, row); err != nil {
			t.Fatal(err)
		}
	}
}
