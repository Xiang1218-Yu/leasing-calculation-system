package service

import (
	"fmt"

	"github.com/tog/leasing-calculation-system/internal/domain"
	"github.com/tog/leasing-calculation-system/internal/store"
)

// UserService 管理平台用户。
type UserService struct {
	store *store.JSONFileStore
	ids   *IDGen
}

func NewUserService(s *store.JSONFileStore, ids *IDGen) *UserService {
	return &UserService{store: s, ids: ids}
}

// CreateInput 创建用户入参。
type CreateUserInput struct {
	Name  string `json:"name"`
	Phone string `json:"phone"`
}

func (s *UserService) Create(in CreateUserInput) (domain.User, error) {
	if in.Name == "" {
		return domain.User{}, fmt.Errorf("name is required")
	}
	u := domain.User{ID: s.ids.Next("U"), Name: in.Name, Phone: in.Phone}
	row, err := rowOf(u)
	if err != nil {
		return domain.User{}, err
	}
	if err := s.store.Upsert("users", row); err != nil {
		return domain.User{}, err
	}
	return u, nil
}

func (s *UserService) Get(id string) (domain.User, error) {
	row, err := s.store.FindByID("users", id)
	if err != nil {
		return domain.User{}, err
	}
	var u domain.User
	if err := fromRow(row, &u); err != nil {
		return domain.User{}, err
	}
	return u, nil
}

func (s *UserService) List() ([]domain.User, error) {
	rows, err := s.store.List("users")
	if err != nil {
		return nil, err
	}
	out := make([]domain.User, 0, len(rows))
	for _, r := range rows {
		var u domain.User
		if err := fromRow(r, &u); err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, nil
}
