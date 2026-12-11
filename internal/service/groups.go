package service

import (
	"context"
	"errors"
	"unicode/utf8"

	"go.mongodb.org/mongo-driver/v2/bson"

	"bmath/internal/models"
	"bmath/internal/repo"
)

var (
	ErrGroupNameRequired = UserError("введите название группы")
	ErrGroupNameTooLong  = UserError("название группы слишком длинное (максимум 40 символов)")
	ErrGroupExists       = UserError("группа с таким названием уже есть")
	ErrGroupNotEmpty     = UserError("в группе есть ученики — сначала переведите их в другую группу")
)

type Groups struct {
	groups *repo.Groups
	users  *repo.Users
}

func NewGroups(groups *repo.Groups, users *repo.Users) *Groups {
	return &Groups{groups: groups, users: users}
}

// GroupWithCount — группа и количество учеников в ней (для списка в админке).
type GroupWithCount struct {
	models.Group
	Students int
}

func (s *Groups) List(ctx context.Context) ([]models.Group, error) {
	return s.groups.List(ctx)
}

func (s *Groups) ByID(ctx context.Context, id bson.ObjectID) (*models.Group, error) {
	return s.groups.ByID(ctx, id)
}

func (s *Groups) Count(ctx context.Context) (int64, error) {
	return s.groups.Count(ctx)
}

func (s *Groups) ListWithCounts(ctx context.Context) ([]GroupWithCount, error) {
	groups, err := s.groups.List(ctx)
	if err != nil {
		return nil, err
	}
	counts, err := s.users.CountByGroup(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]GroupWithCount, len(groups))
	for i, g := range groups {
		out[i] = GroupWithCount{Group: g, Students: counts[g.ID]}
	}
	return out, nil
}

func validateGroupName(name string) (string, error) {
	name = cleanName(name)
	switch {
	case name == "":
		return "", ErrGroupNameRequired
	case utf8.RuneCountInString(name) > 40:
		return "", ErrGroupNameTooLong
	}
	return name, nil
}

func (s *Groups) Create(ctx context.Context, name string) (*models.Group, error) {
	name, err := validateGroupName(name)
	if err != nil {
		return nil, err
	}
	g, err := s.groups.Create(ctx, name)
	if errors.Is(err, repo.ErrDuplicate) {
		return nil, ErrGroupExists
	}
	return g, err
}

func (s *Groups) Rename(ctx context.Context, id bson.ObjectID, name string) error {
	name, err := validateGroupName(name)
	if err != nil {
		return err
	}
	err = s.groups.Rename(ctx, id, name)
	if errors.Is(err, repo.ErrDuplicate) {
		return ErrGroupExists
	}
	return err
}

// Delete удаляет группу, только если в ней нет учеников.
func (s *Groups) Delete(ctx context.Context, id bson.ObjectID) error {
	n, err := s.users.CountInGroup(ctx, id)
	if err != nil {
		return err
	}
	if n > 0 {
		return ErrGroupNotEmpty
	}
	return s.groups.Delete(ctx, id)
}
