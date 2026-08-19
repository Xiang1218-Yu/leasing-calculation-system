package service

import (
	"fmt"

	"github.com/shopspring/decimal"
	"github.com/tog/leasing-calculation-system/internal/domain"
	"github.com/tog/leasing-calculation-system/internal/store"
)

// FineService 负责逾期罚金单的生成与从押金扣除。
type FineService struct {
	store *store.JSONFileStore
	ids   *IDGen
	clock Clock

	// FineRate 每超期一天收取的罚金倍率（相对日租金）。
	// 默认 2，即逾期一天罚 = 2 天租金。
	FineRate decimal.Decimal
}

// NewFineService 构造罚金服务。
func NewFineService(s *store.JSONFileStore, ids *IDGen, clock Clock) *FineService {
	return &FineService{
		store:    s,
		ids:      ids,
		clock:    clock,
		FineRate: decimal.NewFromInt(2),
	}
}

// GenerateForRental 针对 rental 在 asOf 日生成/更新逾期罚金单。
// 若已存在关联罚金单则按最新超期天数刷新金额，不重复新建。
// 返回罚金单与是否产生超期。
func (f *FineService) GenerateForRental(r domain.Rental, asOf string) (domain.OverageFine, bool, error) {
	overdue, err := domain.OverdueDays(r.DueDate, asOf)
	if err != nil {
		return domain.OverageFine{}, false, err
	}
	if overdue <= 0 {
		// 未超期：若有旧罚金单则作废。
		if r.OverageFineID != "" {
			if err := f.markVoid(r.OverageFineID); err != nil {
				return domain.OverageFine{}, false, err
			}
		}
		return domain.OverageFine{}, false, nil
	}

	daily, err := decimal.NewFromString(r.DailyRent)
	if err != nil {
		return domain.OverageFine{}, false, fmt.Errorf("invalid rental daily_rent %q: %w", r.DailyRent, err)
	}
	amount := daily.Mul(decimal.NewFromInt(int64(overdue))).Mul(f.FineRate)

	// 优先复用已关联或已落盘的罚金单，避免租赁记录短暂未回写时重复建单。
	existing, found, err := f.FindForRental(r.ID, r.OverageFineID)
	if err != nil {
		return domain.OverageFine{}, false, err
	}
	if found {
		existing.OverdueDays = overdue
		existing.FineRate = f.FineRate.String()
		existing.Amount = amount.StringFixed(2)
		existing.ToDate = asOf
		existing.Status = domain.FineStatusPending
		if err := f.save(existing); err != nil {
			return domain.OverageFine{}, false, err
		}
		return existing, true, nil
	}

	fromDate, _ := domain.ParseDate(r.DueDate)
	fine := domain.OverageFine{
		ID:          f.ids.Next("F"),
		RentalID:    r.ID,
		UserID:      r.UserID,
		DailyRent:   r.DailyRent,
		OverdueDays: overdue,
		FineRate:    f.FineRate.String(),
		Amount:      amount.StringFixed(2),
		Deducted:    "0.00",
		Status:      domain.FineStatusPending,
		FromDate:    domain.FormatDate(fromDate.AddDate(0, 0, 1)),
		ToDate:      asOf,
		CreatedAt:   domain.FormatDate(f.clock.Now()),
	}
	if err := f.save(fine); err != nil {
		return domain.OverageFine{}, false, err
	}
	return fine, true, nil
}

// FindForRental 查找租赁单当前关联的罚金；关联尚未回写时按 RentalID 兜底复用。
func (f *FineService) FindForRental(rentalID string, preferredID ...string) (domain.OverageFine, bool, error) {
	if len(preferredID) > 0 && preferredID[0] != "" {
		fine, err := f.Get(preferredID[0])
		if err == nil {
			return fine, true, nil
		}
		if err != store.ErrNotFound {
			return domain.OverageFine{}, false, err
		}
	}
	fines, err := f.List()
	if err != nil {
		return domain.OverageFine{}, false, err
	}
	for _, fine := range fines {
		if fine.RentalID == rentalID && fine.Status != domain.FineStatusVoid {
			return fine, true, nil
		}
	}
	return domain.OverageFine{}, false, nil
}

// DeductFromDeposit 从指定租赁单的押金中扣除罚金。
// 扣除额 = min(罚金未付额, 押金可用余额)。更新双方记录，返回实际扣除额与剩余待付罚金。
func (f *FineService) DeductFromDeposit(r *domain.Rental, fine *domain.OverageFine) (deducted, remainingFine decimal.Decimal, err error) {
	depositPaid := domain.DecOrZero(r.DepositPaid)
	refunded := domain.DecOrZero(r.DepositRefunded)
	available := depositPaid.Sub(refunded)

	fineAmt := domain.DecOrZero(fine.Amount)
	already := domain.DecOrZero(fine.Deducted)
	owed := fineAmt.Sub(already)

	if owed.LessThanOrEqual(decimal.Zero) {
		return decimal.Zero, decimal.Zero, nil
	}
	if available.LessThanOrEqual(decimal.Zero) {
		// 无可扣押金：罚金仍 pending。
		return decimal.Zero, owed, nil
	}

	deducted = owed
	if deducted.GreaterThan(available) {
		deducted = available
	}
	remainingFine = owed.Sub(deducted)

	fine.Deducted = already.Add(deducted).StringFixed(2)
	if remainingFine.LessThanOrEqual(decimal.Zero) {
		fine.Status = domain.FineStatusPaid
	} else {
		fine.Status = domain.FineStatusPending
	}
	if err := f.save(*fine); err != nil {
		return decimal.Zero, decimal.Zero, err
	}
	return deducted, remainingFine, nil
}

// markVoid 将罚金单标记为作废（用于未真正超期场景）。
func (f *FineService) markVoid(id string) error {
	fine, err := f.Get(id)
	if err != nil {
		if err == store.ErrNotFound {
			return nil
		}
		return err
	}
	fine.Status = domain.FineStatusVoid
	return f.save(fine)
}

func (f *FineService) save(fine domain.OverageFine) error {
	return f.UpsertFine(fine)
}

// UpsertFine 保存罚金单（供结算流程显式调用）。
func (f *FineService) UpsertFine(fine domain.OverageFine) error {
	row, err := rowOf(fine)
	if err != nil {
		return err
	}
	return f.store.Upsert("overdue_fines", row)
}

// Get 查询罚金单。
func (f *FineService) Get(id string) (domain.OverageFine, error) {
	row, err := f.store.FindByID("overdue_fines", id)
	if err != nil {
		return domain.OverageFine{}, err
	}
	var fine domain.OverageFine
	if err := fromRow(row, &fine); err != nil {
		return domain.OverageFine{}, err
	}
	return fine, nil
}

// List 列出全部罚金单。
func (f *FineService) List() ([]domain.OverageFine, error) {
	rows, err := f.store.List("overdue_fines")
	if err != nil {
		return nil, err
	}
	out := make([]domain.OverageFine, 0, len(rows))
	for _, r := range rows {
		var fine domain.OverageFine
		if err := fromRow(r, &fine); err != nil {
			return nil, err
		}
		out = append(out, fine)
	}
	return out, nil
}
