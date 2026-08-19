package domain

import (
	"fmt"
	"sync"

	"github.com/shopspring/decimal"
)

// DepositStrategy 计算单件商品押金的策略。
// 不同商品类型实现不同策略：帐篷按件定额 + 价值比例，炊具按件定额，灯具按件定额且有最小押金。
type DepositStrategy interface {
	// Calc 返回单件商品应缴押金（元）。value 为商品标价。
	Calc(value decimal.Decimal) decimal.Decimal
	// Name 策略名，用于审计与展示。
	Name() string
}

// ---- 帐篷：按件定额 + 价值比例 ----
// 押金 = max(定额, 标价 × 比例)。
type tentDepositStrategy struct {
	flat    decimal.Decimal // 定额部分
	ratio   decimal.Decimal // 标价比例，如 0.3
}

func (s tentDepositStrategy) Calc(value decimal.Decimal) decimal.Decimal {
	byValue := value.Mul(s.ratio)
	if byValue.GreaterThan(s.flat) {
		return byValue
	}
	return s.flat
}
func (s tentDepositStrategy) Name() string { return "tent: max(flat, value*0.30)" }

// ---- 炊具：按件定额 ----
type stoveDepositStrategy struct{ flat decimal.Decimal }

func (s stoveDepositStrategy) Calc(value decimal.Decimal) decimal.Decimal { return s.flat }
func (s stoveDepositStrategy) Name() string                              { return "stove: flat per item" }

// ---- 灯具：按件定额，且不低于最小押金 ----
type lightDepositStrategy struct {
	flat decimal.Decimal
	min  decimal.Decimal
}

func (s lightDepositStrategy) Calc(value decimal.Decimal) decimal.Decimal {
	d := s.flat
	if d.LessThan(s.min) {
		d = s.min
	}
	return d
}
func (s lightDepositStrategy) Name() string { return "light: max(flat, min)" }

// ---- 默认策略注册表 ----
// 通过策略表实现“不同商品类型 → 不同押金策略”，并支持按需覆盖。
var (
	defaultStrategies     map[ProductType]DepositStrategy
	defaultStrategiesOnce sync.Once
)

func initStrategies() {
	defaultStrategies = map[ProductType]DepositStrategy{
		ProductTypeTent:  tentDepositStrategy{flat: decimal.NewFromFloat(200), ratio: decimal.NewFromFloat(0.30)},
		ProductTypeStove: stoveDepositStrategy{flat: decimal.NewFromFloat(80)},
		ProductTypeLight: lightDepositStrategy{flat: decimal.NewFromFloat(50), min: decimal.NewFromFloat(30)},
	}
}

// DefaultDepositStrategy 返回某商品类型的默认押金策略。
// 未配置的类型回退到“按标价 100%”的兜底策略，确保押金不为 0、不漏收。
func DefaultDepositStrategy(t ProductType) DepositStrategy {
	defaultStrategiesOnce.Do(initStrategies)
	if s, ok := defaultStrategies[t]; ok {
		return s
	}
	return fallbackValueStrategy{}
}

// fallbackValueStrategy 兜底策略：押金 = 标价全额。
type fallbackValueStrategy struct{}

func (fallbackValueStrategy) Calc(value decimal.Decimal) decimal.Decimal { return value }
func (fallbackValueStrategy) Name() string                              { return "fallback: 100% of value" }

// CalcLineDeposit 计算单条租赁行的押金 = 单件押金 × 数量。
func CalcLineDeposit(p Product, qty int) (decimal.Decimal, error) {
	if qty <= 0 {
		return decimal.Zero, fmt.Errorf("quantity must be positive, got %d", qty)
	}
	val, err := decimal.NewFromString(p.Value)
	if err != nil {
		return decimal.Zero, fmt.Errorf("invalid product value %q: %w", p.Value, err)
	}
	strategy := DefaultDepositStrategy(p.Type)
	return strategy.Calc(val).Mul(decimal.NewFromInt(int64(qty))), nil
}

// CalcRentalDeposit 计算整张租赁单的押金合计。
func CalcRentalDeposit(lines []RentalLine, productsByID map[string]Product) (decimal.Decimal, error) {
	total := decimal.Zero
	for _, ln := range lines {
		p, ok := productsByID[ln.ProductID]
		if !ok {
			return decimal.Zero, fmt.Errorf("product not found: %s", ln.ProductID)
		}
		d, err := CalcLineDeposit(p, ln.Quantity)
		if err != nil {
			return decimal.Zero, err
		}
		total = total.Add(d)
	}
	return total, nil
}
