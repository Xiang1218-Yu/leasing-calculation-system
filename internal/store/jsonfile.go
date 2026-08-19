package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
)

// ErrNotFound 未找到记录。
var ErrNotFound = errors.New("record not found")

// JSONFileStore 基于单文件 JSON 的持久化存储。
// 整库一把互斥锁 + 原子写文件，适用于中小规模本地服务。
type JSONFileStore struct {
	mu   sync.RWMutex
	path string
	doc  *document
}

// document 是落盘的根文档，包含所有集合。
type document struct {
	Users        []map[string]any `json:"users"`
	Products     []map[string]any `json:"products"`
	Rentals      []map[string]any `json:"rentals"`
	OverdueFines []map[string]any `json:"overdue_fines"`
	Meta         map[string]any   `json:"meta"`
}

// New 打开或创建一个 store。若文件不存在则初始化空库。
func New(path string) (*JSONFileStore, error) {
	s := &JSONFileStore{path: path}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
		s.doc = &document{
			Users:        []map[string]any{},
			Products:     []map[string]any{},
			Rentals:      []map[string]any{},
			OverdueFines: []map[string]any{},
			Meta:         map[string]any{"version": 1},
		}
		return s, s.flushLocked()
	} else if err != nil {
		return nil, err
	}
	return s, s.load()
}

func (s *JSONFileStore) load() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	b, err := os.ReadFile(s.path)
	if err != nil {
		return err
	}
	var d document
	if err := json.Unmarshal(b, &d); err != nil {
		return fmt.Errorf("decode %s: %w", s.path, err)
	}
	if d.Users == nil {
		d.Users = []map[string]any{}
	}
	if d.Products == nil {
		d.Products = []map[string]any{}
	}
	if d.Rentals == nil {
		d.Rentals = []map[string]any{}
	}
	if d.OverdueFines == nil {
		d.OverdueFines = []map[string]any{}
	}
	if d.Meta == nil {
		d.Meta = map[string]any{"version": 1}
	}
	s.doc = &d
	return nil
}

// flushLocked 将当前文档原子写回磁盘。调用者需持有写锁。
func (s *JSONFileStore) flushLocked() error {
	b, err := json.MarshalIndent(s.doc, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}

// ---- 通用集合读写 ----

func collection(s *JSONFileStore, name string) []map[string]any {
	switch name {
	case "users":
		return s.doc.Users
	case "products":
		return s.doc.Products
	case "rentals":
		return s.doc.Rentals
	case "overdue_fines":
		return s.doc.OverdueFines
	default:
		return nil
	}
}

func cloneRow(row map[string]any) map[string]any {
	copy := make(map[string]any, len(row))
	for key, value := range row {
		copy[key] = value
	}
	return copy
}

func setCollection(s *JSONFileStore, name string, rows []map[string]any) {
	switch name {
	case "users":
		s.doc.Users = rows
	case "products":
		s.doc.Products = rows
	case "rentals":
		s.doc.Rentals = rows
	case "overdue_fines":
		s.doc.OverdueFines = rows
	}
}

// List 返回某集合的全部行（拷贝，避免外部修改）。
func (s *JSONFileStore) List(name string) ([]map[string]any, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	src := collection(s, name)
	out := make([]map[string]any, len(src))
	for i, row := range src {
		out[i] = cloneRow(row)
	}
	return out, nil
}

// FindByID 按 id 字段查询单条。
func (s *JSONFileStore) FindByID(name, id string) (map[string]any, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, r := range collection(s, name) {
		if r["id"] == id {
			return cloneRow(r), nil
		}
	}
	return nil, ErrNotFound
}

// Upsert 新增或按 id 覆盖写一条。
func (s *JSONFileStore) Upsert(name string, row map[string]any) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	id, ok := row["id"].(string)
	if !ok || id == "" {
		return fmt.Errorf("upsert: row missing string id")
	}
	rows := collection(s, name)
	for i, r := range rows {
		if r["id"] == id {
			rows[i] = row
			setCollection(s, name, rows)
			return s.flushLocked()
		}
	}
	rows = append(rows, row)
	setCollection(s, name, rows)
	return s.flushLocked()
}

// ReserveProducts 预占指定商品库存：校验与扣减在同一把写锁内完成，
// 保证并发请求不会同时通过“最后一件”的库存检查并重复扣减。
// requested 为各商品 ID -> 需要数量；任一校验失败则整体不修改库存。
func (s *JSONFileStore) ReserveProducts(requested map[string]int) error {
	if len(requested) == 0 {
		return nil
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	// 先在当前（持锁）快照上完成全部校验，任何一项不通过都立即返回，库存保持不变。
	// updates 以商品在 Products 切片中的下标为键，便于校验通过后直接定位扣减。
	updates := make(map[int]int, len(requested))
	for id, quantity := range requested {
		if quantity <= 0 {
			return fmt.Errorf("reserve products: quantity for %s must be positive", id)
		}
		idx := -1
		for i, product := range s.doc.Products {
			if product["id"] == id {
				idx = i
				break
			}
		}
		if idx == -1 {
			return fmt.Errorf("product not found: %s", id)
		}
		stock, ok := s.doc.Products[idx]["stock"].(float64)
		if !ok {
			return fmt.Errorf("reserve products: invalid stock for %s", id)
		}
		if int(stock) < quantity {
			return fmt.Errorf("insufficient stock for %s: need %d, have %d", id, quantity, int(stock))
		}
		updates[idx] = quantity
	}

	// 全部校验通过后再统一扣减并落盘：确保“要么整单预占成功，要么库存原封不动”。
	for idx, quantity := range updates {
		row := cloneRow(s.doc.Products[idx])
		stock, _ := row["stock"].(float64)
		row["stock"] = stock - float64(quantity)
		s.doc.Products[idx] = row
	}
	return s.flushLocked()
}

// ReleaseProducts 释放（回补）指定商品库存，用于建单后续写失败时的回滚。
// 与 ReserveProducts 对称：在同一把写锁内按 ID 累加回补并落盘。
func (s *JSONFileStore) ReleaseProducts(released map[string]int) error {
	if len(released) == 0 {
		return nil
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	for id, quantity := range released {
		if quantity <= 0 {
			continue
		}
		idx := -1
		for i, product := range s.doc.Products {
			if product["id"] == id {
				idx = i
				break
			}
		}
		if idx == -1 {
			// 商品已不存在，无可回补；忽略以保持回滚幂等。
			continue
		}
		row := cloneRow(s.doc.Products[idx])
		stock, _ := row["stock"].(float64)
		row["stock"] = stock + float64(quantity)
		s.doc.Products[idx] = row
	}
	return s.flushLocked()
}

// Delete 按 id 删除一条。
func (s *JSONFileStore) Delete(name, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	rows := collection(s, name)
	for i, r := range rows {
		if r["id"] == id {
			rows = append(rows[:i], rows[i+1:]...)
			setCollection(s, name, rows)
			return s.flushLocked()
		}
	}
	return ErrNotFound
}
