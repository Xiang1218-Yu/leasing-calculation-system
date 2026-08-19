package service

import (
	"encoding/json"

	"github.com/tog/leasing-calculation-system/internal/domain"
)

// rowOf 把任意结构体序列化为 map[string]any，便于存入 JSONFileStore。
func rowOf(v any) (map[string]any, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	m := map[string]any{}
	if err := json.Unmarshal(b, &m); err != nil {
		return nil, err
	}
	return m, nil
}

// fromRow 把 store 行反序列化到目标结构体。
func fromRow(row map[string]any, dst any) error {
	b, err := json.Marshal(row)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, dst)
}

// productsByID 把产品列表组装成 ID 索引，供押金计算使用。
func productsByID(ps []domain.Product) map[string]domain.Product {
	m := make(map[string]domain.Product, len(ps))
	for i := range ps {
		m[ps[i].ID] = ps[i]
	}
	return m
}
