package domain

import "fmt"

// 商品类型。不同类型采用不同的押金策略（见 deposit_strategy.go）。
type ProductType string

const (
	ProductTypeTent  ProductType = "tent"   // 帐篷：单价较高，按件 + 价值比例
	ProductTypeStove ProductType = "stove"  // 炊具：按件定额
	ProductTypeLight ProductType = "light"  // 灯具：按件定额 + 最小押金
)

// AllProductTypes 返回系统支持的全部商品类型，便于校验与展示。
func AllProductTypes() []ProductType {
	return []ProductType{ProductTypeTent, ProductTypeStove, ProductTypeLight}
}

// ParseProductType 将字符串解析为 ProductType，非法值返回错误。
func ParseProductType(s string) (ProductType, error) {
	switch ProductType(s) {
	case ProductTypeTent, ProductTypeStove, ProductTypeLight:
		return ProductType(s), nil
	default:
		return "", fmt.Errorf("unknown product type: %q", s)
	}
}

// Product 商品。value 为商品标价（用于按价值比例计押金），daily_rent 为按天租金。
type Product struct {
	ID          string      `json:"id"`
	Name        string      `json:"name"`
	Type        ProductType `json:"type"`
	Value       string      `json:"value"`        // 标价，单位元（decimal 字符串，避免浮点误差）
	DailyRent   string      `json:"daily_rent"`   // 日租金，单位元（decimal 字符串）
	Stock       int         `json:"stock"`        // 可租库存
	Description string      `json:"description,omitempty"`
}

// 租赁单状态。
type RentalStatus string

const (
	RentalStatusActive    RentalStatus = "active"     // 借出中
	RentalStatusReturned  RentalStatus = "returned"   // 已正常归还
	RentalStatusOverdue   RentalStatus = "overdue"    // 已逾期（未归还，已产生罚金单）
	RentalStatusClosed    RentalStatus = "closed"     // 已结清（押金结算完毕）
)

// Rental 租赁单。一张租赁单可包含多个租赁行（不同商品），共享同一押金与计费周期。
type Rental struct {
	ID              string       `json:"id"`
	UserID          string       `json:"user_id"`
	Lines           []RentalLine `json:"lines"`
	Deposit         string       `json:"deposit"`         // 应收押金，元（decimal 字符串）
	DepositPaid     string       `json:"deposit_paid"`    // 实收押金，元
	DepositRefunded string       `json:"deposit_refunded"`// 已退还押金，元
	DailyRent       string       `json:"daily_rent"`      // 该租赁单合计日租金（所有行之和）
	Status          RentalStatus `json:"status"`
	StartDate       string       `json:"start_date"`      // YYYY-MM-DD，计费起始日（含）
	DueDate         string       `json:"due_date"`        // YYYY-MM-DD，应还日（含），超期从次日算起
	ReturnDate      string       `json:"return_date,omitempty"` // 实际归还日，YYYY-MM-DD
	OverageFineID   string       `json:"overage_fine_id,omitempty"` // 关联的逾期罚金单 ID
	CreatedAt       string       `json:"created_at"`
}

// RentalLine 租赁行：某商品租借数量。
type RentalLine struct {
	ProductID string `json:"product_id"`
	Quantity  int    `json:"quantity"`
}

// 罚金单状态。
type FineStatus string

const (
	FineStatusPending FineStatus = "pending"  // 已生成待扣
	FineStatusPaid    FineStatus = "paid"     // 已从押金扣除结清
	FineStatusVoid    FineStatus = "void"     // 作废（如归还后发现未真正超期等）
)

// OverageFine 逾期罚金单。按超期天数 × 日租金 × 倍率计算，从押金扣除。
type OverageFine struct {
	ID          string     `json:"id"`
	RentalID    string     `json:"rental_id"`
	UserID      string     `json:"user_id"`
	DailyRent   string     `json:"daily_rent"`    // 计费基数日租金（与租赁单一致）
	OverdueDays int        `json:"overdue_days"`  // 超期天数
	FineRate    string     `json:"fine_rate"`     // 罚金倍率（如 "2" 表示 2 倍日租金/天），decimal 字符串
	Amount      string     `json:"amount"`        // 罚金金额，元
	Deducted    string     `json:"deducted"`      // 已从押金扣除金额，元
	Status      FineStatus `json:"status"`
	FromDate    string     `json:"from_date"`     // 逾期起算日（应还日次日）
	ToDate      string     `json:"to_date"`       // 逾期计算截止日
	CreatedAt   string     `json:"created_at"`
}

// User 平台用户。
type User struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Phone    string `json:"phone,omitempty"`
	Deposit  string `json:"deposit_held,omitempty"`  // 当前被冻结押金合计，元（便于账户概览）
}
