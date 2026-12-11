package service

import (
	"context"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"

	"bmath/internal/models"
	"bmath/internal/repo"
)

const LeaderboardSize = 10

const (
	ScopeGroup = "group"
	ScopeAll   = "all"
)

// Ranking — лидерборды (SPEC 6.3).
type Ranking struct {
	users    *repo.Users
	groups   *repo.Groups
	progress *repo.Progress
}

func NewRanking(users *repo.Users, groups *repo.Groups, progress *repo.Progress) *Ranking {
	return &Ranking{users: users, groups: groups, progress: progress}
}

type LeaderRow struct {
	Place     int
	User      models.User
	GroupName string
	Me        bool
}

type Leaderboard struct {
	Scope   string
	Rows    []LeaderRow // топ (или все, если limit = 0)
	Me      *LeaderRow  // моё место, если я не попал в Rows
	Count   int         // всего участников
	NoGroup bool        // групповой рейтинг, а у ученика нет группы
}

// NormalizeScope — «group» или «all» (по умолчанию group).
func NormalizeScope(s string) string {
	if s == ScopeAll {
		return ScopeAll
	}
	return ScopeGroup
}

// ForStudent — рейтинг для ученика: его группа или общий, топ-10 + своё место.
func (s *Ranking) ForStudent(ctx context.Context, me *models.User, scope string) (*Leaderboard, error) {
	scope = NormalizeScope(scope)
	if scope == ScopeGroup && me.GroupID == nil {
		return &Leaderboard{Scope: scope, NoGroup: true}, nil
	}
	var groupID *bson.ObjectID
	if scope == ScopeGroup {
		groupID = me.GroupID
	}
	return s.board(ctx, scope, groupID, me.ID, LeaderboardSize)
}

// ForAdmin — полный рейтинг группы (groupID != nil) или общий.
func (s *Ranking) ForAdmin(ctx context.Context, groupID *bson.ObjectID) (*Leaderboard, error) {
	scope := ScopeAll
	if groupID != nil {
		scope = ScopeGroup
	}
	return s.board(ctx, scope, groupID, bson.ObjectID{}, 0)
}

func (s *Ranking) board(ctx context.Context, scope string, groupID *bson.ObjectID, me bson.ObjectID, limit int) (*Leaderboard, error) {
	users, err := s.users.Ranking(ctx, groupID)
	if err != nil {
		return nil, err
	}
	groups, err := s.groups.List(ctx)
	if err != nil {
		return nil, err
	}
	names := make(map[bson.ObjectID]string, len(groups))
	for _, g := range groups {
		names[g.ID] = g.Name
	}
	b := &Leaderboard{Scope: scope, Count: len(users)}
	for i, u := range users {
		row := LeaderRow{Place: i + 1, User: u, GroupName: groupName(names, u.GroupID), Me: !me.IsZero() && u.ID == me}
		switch {
		case limit == 0 || i < limit:
			b.Rows = append(b.Rows, row)
		case row.Me:
			b.Me = &row
		}
	}
	return b, nil
}

// Places — место ученика в группе и в общем рейтинге (0 — не участвует, например заблокирован).
func (s *Ranking) Places(ctx context.Context, me *models.User) (group, all int, err error) {
	if me.GroupID != nil {
		if group, err = s.place(ctx, me.GroupID, me.ID); err != nil {
			return 0, 0, err
		}
	}
	all, err = s.place(ctx, nil, me.ID)
	return group, all, err
}

func (s *Ranking) place(ctx context.Context, groupID *bson.ObjectID, id bson.ObjectID) (int, error) {
	users, err := s.users.Ranking(ctx, groupID)
	if err != nil {
		return 0, err
	}
	for i, u := range users {
		if u.ID == id {
			return i + 1, nil
		}
	}
	return 0, nil
}

// Reset обнуляет BCoin учеников группы (или всех) — например, в начале четверти.
// Каждое обнуление пишется в историю. Решённые задачи остаются решёнными.
// Возвращает, у скольких учеников был ненулевой баланс.
func (s *Ranking) Reset(ctx context.Context, admin *models.User, groupID *bson.ObjectID) (int, error) {
	students, err := s.users.ListStudents(ctx, groupID)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, u := range students {
		before, err := s.users.ResetCoins(ctx, u.ID)
		if err != nil {
			return n, err
		}
		if before == 0 {
			continue
		}
		n++
		adminID := admin.ID
		if err := s.progress.AddCoinTransaction(ctx, &models.CoinTransaction{
			UserID: u.ID, Amount: -before, Reason: models.CoinReasonReset,
			AdminID: &adminID, CreatedAt: time.Now().UTC(),
		}); err != nil {
			return n, err
		}
	}
	return n, nil
}
