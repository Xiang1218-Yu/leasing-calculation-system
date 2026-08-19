package service

import (
	"fmt"

	"github.com/shopspring/decimal"
	"github.com/tog/leasing-calculation-system/internal/domain"
	"github.com/tog/leasing-calculation-system/internal/store"
)

// ProductService 管理商品：增删改查、库存校验。
type ProductService struct {
	store *store.JSONFileStore
	ids   *IDGen
}

func NewProductService(s *store.JSONFileStore, ids *IDGen) *ProductService {
	return &ProductService{store: s, ids: ids}
}

// CreateInput 创建商品入参。
type CreateProductInput struct {
	Name        string             `json:"name"`
	Type        domain.ProductType `json:"type"`
	Value       string             `json:"value"`
	DailyRent   string             `json:"daily_rent"`
	Stock       int                `json:"stock"`
	Description string             `json:"description"`
}

// Create 新建商品并返回。同时返回其单件押金（按策略计算）。
func (s *ProductService) Create(in CreateProductInput) (domain.Product, decimal.Decimal, error) {
	if in.Name == "" {
		return domain.Product{}, decimal.Zero, fmt.Errorf("name is required")
	}
	if _, err := domain.ParseProductType(string(in.Type)); err != nil {
		return domain.Product{}, decimal.Zero, err
	}
	val, err := decimal.NewFromString(in.Value)
	if err != nil || val.LessThanOrEqual(decimal.Zero) {
		return domain.Product{}, decimal.Zero, fmt.Errorf("invalid value %q", in.Value)
	}
	rent, err := decimal.NewFromString(in.DailyRent)
	if err != nil || rent.LessThan(decimal.Zero) {
		return domain.Product{}, decimal.Zero, fmt.Errorf("invalid daily_rent %q", in.DailyRent)
	}
	if in.Stock < 0 {
		return domain.Product{}, decimal.Zero, fmt.Errorf("stock must be >= 0")
	}
	p := domain.Product{
		ID:          s.ids.Next("P"),
		Name:        in.Name,
		Type:        in.Type,
		Value:       val.StringFixed(2),
		DailyRent:   rent.StringFixed(2),
		Stock:       in.Stock,
		Description: in.Description,
	}
	row, err := rowOf(p)
	if err != nil {
		return domain.Product{}, decimal.Zero, err
	}
	if err := s.store.Upsert("products", row); err != nil {
		return domain.Product{}, decimal.Zero, err
	}
	dep, err := domain.CalcLineDeposit(p, 1)
	return p, dep, err
}

// Get 查询商品。
func (s *ProductService) Get(id string) (domain.Product, error) {
	row, err := s.store.FindByID("products", id)
	if err != nil {
		return domain.Product{}, err
	}
	var p domain.Product
	if err := fromRow(row, &p); err != nil {
		return domain.Product{}, err
	}
	return p, nil
}

// List 列出全部商品。
func (s *ProductService) List() ([]domain.Product, error) {
	rows, err := s.store.List("products")
	if err != nil {
		return nil, err
	}
	out := make([]domain.Product, 0, len(rows))
	for _, r := range rows {
		var p domain.Product
		if err := fromRow(r, &p); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, nil
}

// productsByIDMap 内部用：从 store 读取并构造 ID 索引。
func (s *ProductService) productsByIDMap() (map[string]domain.Product, error) {
	ps, err := s.List()
	if err != nil {
		return nil, err
	}
	return productsByID(ps), nil
}
