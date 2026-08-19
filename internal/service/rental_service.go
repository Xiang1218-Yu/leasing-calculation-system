package service

import (
	"fmt"
	"sync"

	"github.com/shopspring/decimal"
	"github.com/tog/leasing-calculation-system/internal/domain"
	"github.com/tog/leasing-calculation-system/internal/store"
)

// RentalService 负责租赁单生命周期：建单、计费、归还结算、逾期检查。
type RentalService struct {
	store     *store.JSONFileStore
	ids       *IDGen
	clock     Clock
	fine      *FineService
	overdueMu sync.Mutex
}

func NewRentalService(s *store.JSONFileStore, ids *IDGen, clock Clock, fine *FineService) *RentalService {
	return &RentalService{store: s, ids: ids, clock: clock, fine: fine}
}

// CreateInput 建单入参。
type CreateRentalInput struct {
	UserID    string              `json:"user_id"`
	StartDate string              `json:"start_date"` // YYYY-MM-DD，计费起始（含）
	DueDate   string              `json:"due_date"`   // YYYY-MM-DD，应还日（含）
	Lines     []domain.RentalLine `json:"lines"`
}

// Create 建立租赁单：校验商品与库存、计算押金与日租金合计、扣库存、写库。
func (s *RentalService) Create(in CreateRentalInput) (domain.Rental, error) {
	if in.UserID == "" {
		return domain.Rental{}, fmt.Errorf("user_id is required")
	}
	if _, err := s.store.FindByID("users", in.UserID); err != nil {
		return domain.Rental{}, fmt.Errorf("user: %w", err)
	}
	if len(in.Lines) == 0 {
		return domain.Rental{}, fmt.Errorf("at least one rental line is required")
	}
	if _, err := domain.ParseDate(in.StartDate); err != nil {
		return domain.Rental{}, fmt.Errorf("start_date: %w", err)
	}
	due, err := domain.ParseDate(in.DueDate)
	if err != nil {
		return domain.Rental{}, fmt.Errorf("due_date: %w", err)
	}
	start, _ := domain.ParseDate(in.StartDate)
	if due.Before(start) {
		return domain.Rental{}, fmt.Errorf("due_date %s is before start_date %s", in.DueDate, in.StartDate)
	}

	// 校验商品与数量、库存（整张单原子预占）。
	products, err := s.ProductIndex()
	if err != nil {
		return domain.Rental{}, err
	}
	seen := map[string]int{}
	for _, ln := range in.Lines {
		if ln.Quantity <= 0 {
			return domain.Rental{}, fmt.Errorf("line quantity must be positive: %s x%d", ln.ProductID, ln.Quantity)
		}
		if _, ok := products[ln.ProductID]; !ok {
			return domain.Rental{}, fmt.Errorf("product not found: %s", ln.ProductID)
		}
		seen[ln.ProductID] += ln.Quantity
	}
	for pid, qty := range seen {
		if qty > products[pid].Stock {
			return domain.Rental{}, fmt.Errorf("insufficient stock for %s: need %d, have %d", pid, qty, products[pid].Stock)
		}
	}

	// 押金（按类型策略）与日租金合计。
	deposit, err := domain.CalcRentalDeposit(in.Lines, products)
	if err != nil {
		return domain.Rental{}, err
	}
	dailySum := decimal.Zero
	for _, ln := range in.Lines {
		d, _ := decimal.NewFromString(products[ln.ProductID].DailyRent)
		dailySum = dailySum.Add(d.Mul(decimal.NewFromInt(int64(ln.Quantity))))
	}

	r := domain.Rental{
		ID:              s.ids.Next("R"),
		UserID:          in.UserID,
		Lines:           in.Lines,
		Deposit:         deposit.StringFixed(2),
		DepositPaid:     "0.00",
		DepositRefunded: "0.00",
		DailyRent:       dailySum.StringFixed(2),
		Status:          domain.RentalStatusActive,
		StartDate:       in.StartDate,
		DueDate:         in.DueDate,
		CreatedAt:       domain.FormatDate(s.clock.Now()),
	}

	// 扣库存。
	for pid, qty := range seen {
		p := products[pid]
		p.Stock -= qty
		row, err := rowOf(p)
		if err != nil {
			return domain.Rental{}, err
		}
		if err := s.store.Upsert("products", row); err != nil {
			return domain.Rental{}, err
		}
	}

	row, err := rowOf(r)
	if err != nil {
		return domain.Rental{}, err
	}
	if err := s.store.Upsert("rentals", row); err != nil {
		return domain.Rental{}, err
	}
	return r, nil
}

// PayDeposit 用户缴纳押金。
func (s *RentalService) PayDeposit(rentalID, amount string) (domain.Rental, error) {
	r, err := s.Get(rentalID)
	if err != nil {
		return domain.Rental{}, err
	}
	amt, err := decimal.NewFromString(amount)
	if err != nil || amt.LessThanOrEqual(decimal.Zero) {
		return domain.Rental{}, fmt.Errorf("invalid amount %q", amount)
	}
	paid := domain.DecOrZero(r.DepositPaid).Add(amt)
	r.DepositPaid = paid.StringFixed(2)
	row, err := rowOf(r)
	if err != nil {
		return domain.Rental{}, err
	}
	if err := s.store.Upsert("rentals", row); err != nil {
		return domain.Rental{}, err
	}
	return r, nil
}

// RentalCharge 计算截至 asOf 的应付租金（含期内与超期租金部分）。
// 期内租金 = 日租金合计 × 计费天数（start..min(asOf,due)）。
// 超期部分的租金不计入租金单，而是经罚金单按倍率收取（避免重复）。
func (s *RentalService) RentalCharge(r domain.Rental, asOf string) (charge decimal.Decimal, days int, err error) {
	end := r.DueDate
	if asOf != "" {
		if ao, perr := domain.ParseDate(asOf); perr == nil {
			if due, derr := domain.ParseDate(r.DueDate); derr == nil && ao.Before(due) {
				end = asOf
			}
		}
	}
	days, err = domain.DaysInclusive(r.StartDate, end)
	if err != nil {
		return decimal.Zero, 0, err
	}
	if days < 0 {
		days = 0
	}
	daily, err := decimal.NewFromString(r.DailyRent)
	if err != nil {
		return decimal.Zero, 0, fmt.Errorf("invalid rental daily_rent %q: %w", r.DailyRent, err)
	}
	return daily.Mul(decimal.NewFromInt(int64(days))), days, nil
}

// CheckOverdue 检查租赁单是否逾期，并触发罚金单生成与押金扣除。
// asOf 为检查基准日，通常为今天。
func (s *RentalService) CheckOverdue(rentalID, asOf string) (domain.Rental, *domain.OverageFine, error) {
	s.overdueMu.Lock()
	defer s.overdueMu.Unlock()

	r, err := s.Get(rentalID)
	if err != nil {
		return domain.Rental{}, nil, err
	}
	if r.Status != domain.RentalStatusActive {
		return r, nil, nil
	}
	if r.OverageFineID == "" {
		existing, found, findErr := s.fine.FindForRental(r.ID)
		if findErr != nil {
			return domain.Rental{}, nil, findErr
		}
		if found {
			r.OverageFineID = existing.ID
		}
	}
	fine, overdue, err := s.fine.GenerateForRental(r, asOf)
	if err != nil {
		return domain.Rental{}, nil, err
	}
	if !overdue {
		// 若此前为 overdue 现已不超期，回退为 active。
		if r.Status == domain.RentalStatusOverdue {
			r.Status = domain.RentalStatusActive
			if err := s.save(r); err != nil {
				return domain.Rental{}, nil, err
			}
		}
		return r, nil, nil
	}
	r.Status = domain.RentalStatusOverdue
	r.OverageFineID = fine.ID
	// 立即从押金扣除可用部分。
	if fine.Status != domain.FineStatusPaid {
		deducted, _, derr := s.fine.DeductFromDeposit(&r, &fine)
		if derr != nil {
			return domain.Rental{}, nil, derr
		}
		if deducted.GreaterThan(decimal.Zero) {
			r.DepositRefunded = domain.DecOrZero(r.DepositRefunded).Add(deducted).StringFixed(2)
		}
	}
	if err := s.save(r); err != nil {
		return domain.Rental{}, nil, err
	}
	return r, &fine, nil
}

// ReturnInput 归还入参。
type ReturnInput struct {
	RentalID   string `json:"rental_id"`
	ReturnDate string `json:"return_date"` // YYYY-MM-DD
}

// ReturnResult 归还结算结果。
type ReturnResult struct {
	Rental          domain.Rental
	Fine            *domain.OverageFine // 若产生逾期罚金
	RentCharge      string              // 应付租金
	FineCharge      string              // 罚金金额（若有）
	TotalDeducted   string              // 租金+罚金合计从押金扣除
	DepositRefunded string              // 退还给用户的押金
}

// Return 归还装备并结算：计算租金与逾期罚金，从押金扣除后退还剩余押金、回补库存。
func (s *RentalService) Return(in ReturnInput) (ReturnResult, error) {
	var res ReturnResult
	r, err := s.Get(in.RentalID)
	if err != nil {
		return res, err
	}
	if r.Status == domain.RentalStatusReturned || r.Status == domain.RentalStatusClosed {
		return res, fmt.Errorf("rental %s already %s", r.ID, r.Status)
	}
	rd, err := domain.ParseDate(in.ReturnDate)
	if err != nil {
		return res, fmt.Errorf("return_date: %w", err)
	}
	start, _ := domain.ParseDate(r.StartDate)
	if rd.Before(start) {
		return res, fmt.Errorf("return_date %s is before start_date %s", in.ReturnDate, r.StartDate)
	}
	r.ReturnDate = in.ReturnDate

	// 1) 应付租金（计至实际归还日；含超期天数，按 1 倍日租金）。
	rent, _, err := s.chargeThroughReturn(r, in.ReturnDate)
	if err != nil {
		return res, err
	}
	res.RentCharge = rent.StringFixed(2)

	// 2) 生成/刷新逾期罚金单（基于 due 之后的超期天数，倍率收取）。
	var finePtr *domain.OverageFine
	overdue, err := domain.OverdueDays(r.DueDate, in.ReturnDate)
	if err != nil {
		return res, err
	}
	if overdue > 0 {
		fine, _, ferr := s.fine.GenerateForRental(r, in.ReturnDate)
		if ferr != nil {
			return res, ferr
		}
		finePtr = &fine
		res.FineCharge = domain.DecOrZero(fine.Amount).StringFixed(2)
		res.Fine = finePtr
		r.OverageFineID = fine.ID
	}

	// 3) 押金结算：先扣租金（核心债务），再扣罚金（惩罚性）。
	depositPaid := domain.DecOrZero(r.DepositPaid)
	used := decimal.Zero

	rentDeducted := rent
	if rentDeducted.GreaterThan(depositPaid) {
		rentDeducted = depositPaid
	}
	used = used.Add(rentDeducted)

	var fineDeducted decimal.Decimal
	if finePtr != nil {
		available := depositPaid.Sub(used)
		// 将 fine 视作“已扣除 0”，让 DeductFromDeposit 在可用余额内扣。
		finePtr.Deducted = "0.00"
		finePtr.Status = domain.FineStatusPending
		_ = available // DeductFromDeposit 内部读取 r.DepositRefunded，这里需直接传可用额。
		// 直接计算，避免与 r.DepositRefunded 状态耦合：
		owed := domain.DecOrZero(finePtr.Amount)
		if owed.GreaterThan(available) {
			fineDeducted = available
		} else {
			fineDeducted = owed
		}
		finePtr.Deducted = fineDeducted.StringFixed(2)
		if fineDeducted.GreaterThanOrEqual(domain.DecOrZero(finePtr.Amount)) {
			finePtr.Status = domain.FineStatusPaid
		} else {
			finePtr.Status = domain.FineStatusPending
		}
		used = used.Add(fineDeducted)
		if err := s.fine.UpsertFine(*finePtr); err != nil {
			return res, err
		}
	}

	r.DepositRefunded = used.StringFixed(2)
	totalDeducted := used
	res.TotalDeducted = totalDeducted.StringFixed(2)

	// 4) 剩余押金退还。
	refund := depositPaid.Sub(totalDeducted)
	if refund.LessThan(decimal.Zero) {
		refund = decimal.Zero
	}
	res.DepositRefunded = refund.StringFixed(2)

	// 5) 状态：罚金已付清（或无罚金）且押金足以覆盖租金 -> closed；否则 returned（欠费待补）。
	rentCovered := rentDeducted.GreaterThanOrEqual(rent)
	fineCovered := finePtr == nil || finePtr.Status == domain.FineStatusPaid
	if rentCovered && fineCovered {
		r.Status = domain.RentalStatusClosed
	} else {
		r.Status = domain.RentalStatusReturned
	}

	// 6) 回补库存。
	if err := s.restoreStock(r); err != nil {
		return res, err
	}

	if err := s.save(r); err != nil {
		return res, err
	}
	res.Rental = r
	return res, nil
}

// chargeThroughReturn 计算至归还日的全部租金（含超期天数，1 倍）。
// 与 RentalCharge 不同：归还结算时按实际占用天数计租金，超期另收罚金。
func (s *RentalService) chargeThroughReturn(r domain.Rental, returnDate string) (decimal.Decimal, int, error) {
	days, err := domain.DaysInclusive(r.StartDate, returnDate)
	if err != nil {
		return decimal.Zero, 0, err
	}
	if days < 0 {
		days = 0
	}
	daily, err := decimal.NewFromString(r.DailyRent)
	if err != nil {
		return decimal.Zero, 0, fmt.Errorf("invalid rental daily_rent %q: %w", r.DailyRent, err)
	}
	return daily.Mul(decimal.NewFromInt(int64(days))), days, nil
}

// restoreStock 归还后回补各商品库存。
func (s *RentalService) restoreStock(r domain.Rental) error {
	products, err := s.ProductIndex()
	if err != nil {
		return err
	}
	seen := map[string]int{}
	for _, ln := range r.Lines {
		seen[ln.ProductID] += ln.Quantity
	}
	for pid, qty := range seen {
		p, ok := products[pid]
		if !ok {
			continue
		}
		p.Stock += qty
		row, err := rowOf(p)
		if err != nil {
			return err
		}
		if err := s.store.Upsert("products", row); err != nil {
			return err
		}
	}
	return nil
}

func (s *RentalService) save(r domain.Rental) error {
	row, err := rowOf(r)
	if err != nil {
		return err
	}
	return s.store.Upsert("rentals", row)
}

// Get 查询租赁单。
func (s *RentalService) Get(id string) (domain.Rental, error) {
	row, err := s.store.FindByID("rentals", id)
	if err != nil {
		return domain.Rental{}, err
	}
	var r domain.Rental
	if err := fromRow(row, &r); err != nil {
		return domain.Rental{}, err
	}
	return r, nil
}

// List 列出全部租赁单。
func (s *RentalService) List() ([]domain.Rental, error) {
	rows, err := s.store.List("rentals")
	if err != nil {
		return nil, err
	}
	out := make([]domain.Rental, 0, len(rows))
	for _, r := range rows {
		var rt domain.Rental
		if err := fromRow(r, &rt); err != nil {
			return nil, err
		}
		out = append(out, rt)
	}
	return out, nil
}

// ProductIndex 从 store 读取商品并构造 ID 索引。
func (s *RentalService) ProductIndex() (map[string]domain.Product, error) {
	rows, err := s.store.List("products")
	if err != nil {
		return nil, err
	}
	ps := make([]domain.Product, 0, len(rows))
	for _, r := range rows {
		var p domain.Product
		if err := fromRow(r, &p); err != nil {
			return nil, err
		}
		ps = append(ps, p)
	}
	return productsByID(ps), nil
}

var _ = store.ErrNotFound // 引用保证（错误处理中已使用）
