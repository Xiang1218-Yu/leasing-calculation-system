package service

import (
	"github.com/tog/leasing-calculation-system/internal/domain"
	"github.com/tog/leasing-calculation-system/internal/store"
)

// Container 聚合所有服务与依赖，便于 HTTP 层统一注入。
type Container struct {
	Store *store.JSONFileStore
	Clock Clock
	IDs   *IDGen

	Product *ProductService
	User    *UserService
	Rental  *RentalService
	Fine    *FineService
}

// NewContainer 构造服务容器并完成相互装配。
func NewContainer(s *store.JSONFileStore, clock Clock, ids *IDGen) *Container {
	c := &Container{Store: s, Clock: clock, IDs: ids}
	c.Product = NewProductService(s, ids)
	c.User = NewUserService(s, ids)
	c.Fine = NewFineService(s, ids, clock)
	c.Rental = NewRentalService(s, ids, clock, c.Fine)
	return c
}

// ScanOverdue 扫描所有 active 租赁单，对超期者生成罚金单并从押金扣除。
// 返回扫描报告：扫描数、新增逾期数、产生的罚金单。
func (c *Container) ScanOverdue(asOf string) (ScanReport, error) {
	var report ScanReport
	rentals, err := c.Rental.List()
	if err != nil {
		return report, err
	}
	report.Scanned = len(rentals)
	for i := range rentals {
		if rentals[i].Status != domain.RentalStatusActive {
			continue
		}
		_, fine, err := c.Rental.CheckOverdue(rentals[i].ID, asOf)
		if err != nil {
			return report, err
		}
		if fine != nil {
			report.Overdue++
			report.NewFines = append(report.NewFines, *fine)
		}
	}
	return report, nil
}

// ScanReport 超期扫描报告。
type ScanReport struct {
	Scanned  int                  `json:"scanned"`
	Overdue  int                  `json:"overdue"`
	NewFines []domain.OverageFine `json:"new_fines,omitempty"`
}

// SeedDemoData 写入一组示例商品与用户，便于首次运行体验。
func (c *Container) SeedDemoData() error {
	for _, p := range []domain.Product{
		{ID: "P000001", Name: "四人双层帐篷", Type: domain.ProductTypeTent, Value: "1200", DailyRent: "60", Stock: 5, Description: "防水透气，含地钉"},
		{ID: "P000002", Name: "高山气化炉", Type: domain.ProductTypeStove, Value: "400", DailyRent: "20", Stock: 8, Description: "防风炉头"},
		{ID: "P000003", Name: "可充电营地灯", Type: domain.ProductTypeLight, Value: "150", DailyRent: "10", Stock: 12, Description: "三档调光"},
	} {
		row, err := rowOf(p)
		if err != nil {
			return err
		}
		if err := c.Store.Upsert("products", row); err != nil {
			return err
		}
	}
	for _, u := range []domain.User{
		{ID: "U000001", Name: "张三", Phone: "13800000001"},
		{ID: "U000002", Name: "李四", Phone: "13800000002"},
	} {
		row, err := rowOf(u)
		if err != nil {
			return err
		}
		if err := c.Store.Upsert("users", row); err != nil {
			return err
		}
	}
	return nil
}
