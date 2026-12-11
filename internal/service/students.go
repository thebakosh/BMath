package service

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"go.mongodb.org/mongo-driver/v2/bson"

	"bmath/internal/models"
	"bmath/internal/repo"
	"bmath/internal/translit"
)

const MaxBulkStudents = 200

const bom = string(rune(0xFEFF)) // маркер UTF-8 в начале CSV из Excel

var (
	ErrNameRequired  = UserError("укажите имя и фамилию")
	ErrNameTooLong   = UserError("имя или фамилия слишком длинные")
	ErrGroupRequired = UserError("выберите группу")
	ErrGroupNotFound = UserError("группа не найдена")
	ErrLoginTaken    = UserError("такой логин уже занят")
	ErrLoginInvalid  = UserError("логин: 3–32 символа, латинские буквы, цифры, точка, дефис или подчёркивание")
	ErrLoginFailed   = UserError("не удалось подобрать свободный логин — задайте его вручную")
)

var loginRe = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{2,31}$`)

// Credentials — данные для карточки доступа. Пароль в открытом виде живёт только здесь.
type Credentials struct {
	UserID    bson.ObjectID
	FirstName string
	LastName  string
	GroupName string
	Login     string
	Password  string
}

func (c Credentials) FullName() string { return strings.TrimSpace(c.LastName + " " + c.FirstName) }

type NewStudent struct {
	FirstName string
	LastName  string
	GroupID   bson.ObjectID
	Login     string // пусто — сгенерировать
	Password  string // пусто — сгенерировать
}

type Students struct {
	users    *repo.Users
	groups   *repo.Groups
	sessions *repo.Sessions
	progress *repo.Progress
}

func NewStudents(users *repo.Users, groups *repo.Groups, sessions *repo.Sessions, progress *repo.Progress) *Students {
	return &Students{users: users, groups: groups, sessions: sessions, progress: progress}
}

// SuggestLogin подбирает свободный логин: aruzhan.k, aruzhan.k2, aruzhan.k3…
func (s *Students) SuggestLogin(ctx context.Context, firstName, lastName string) (string, error) {
	base := translit.LoginBase(firstName, lastName)
	if base == "" {
		base = "student"
	}
	if len(base) < 3 { // «Ли» → «li.» слишком коротко для правила логина
		base += "01"
	}
	if len(base) > 28 {
		base = strings.TrimRight(base[:28], ".")
	}
	for i := 1; i <= 999; i++ {
		candidate := base
		if i > 1 {
			candidate = base + strconv.Itoa(i)
		}
		exists, err := s.users.LoginExists(ctx, candidate)
		if err != nil {
			return "", err
		}
		if !exists {
			return candidate, nil
		}
	}
	return "", ErrLoginFailed
}

func cleanName(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

// Create создаёт ученика и возвращает данные для карточки доступа.
func (s *Students) Create(ctx context.Context, in NewStudent) (*Credentials, error) {
	in.FirstName, in.LastName = cleanName(in.FirstName), cleanName(in.LastName)
	if in.FirstName == "" || in.LastName == "" {
		return nil, ErrNameRequired
	}
	if utf8.RuneCountInString(in.FirstName) > 50 || utf8.RuneCountInString(in.LastName) > 50 {
		return nil, ErrNameTooLong
	}
	if in.GroupID.IsZero() {
		return nil, ErrGroupRequired
	}
	group, err := s.groups.ByID(ctx, in.GroupID)
	if errors.Is(err, repo.ErrNotFound) {
		return nil, ErrGroupNotFound
	}
	if err != nil {
		return nil, err
	}

	password := in.Password
	if password == "" {
		password = GeneratePassword()
	} else if err := ValidatePassword(password); err != nil {
		return nil, err
	}
	hash, err := HashPassword(password)
	if err != nil {
		return nil, err
	}

	manualLogin := NormalizeLogin(in.Login)
	if manualLogin != "" && !loginRe.MatchString(manualLogin) {
		return nil, ErrLoginInvalid
	}

	// Если логин генерируется, между проверкой и вставкой его может занять кто-то ещё —
	// тогда пробуем следующий.
	for attempt := 0; attempt < 5; attempt++ {
		login := manualLogin
		if login == "" {
			if login, err = s.SuggestLogin(ctx, in.FirstName, in.LastName); err != nil {
				return nil, err
			}
		}
		u := &models.User{
			FirstName:          in.FirstName,
			LastName:           in.LastName,
			Login:              login,
			PasswordHash:       hash,
			MustChangePassword: true,
			Role:               models.RoleStudent,
			GroupID:            &group.ID,
		}
		err = s.users.Create(ctx, u)
		if errors.Is(err, repo.ErrDuplicate) {
			if manualLogin != "" {
				return nil, ErrLoginTaken
			}
			continue
		}
		if err != nil {
			return nil, err
		}
		return &Credentials{
			UserID: u.ID, FirstName: u.FirstName, LastName: u.LastName,
			GroupName: group.Name, Login: login, Password: password,
		}, nil
	}
	return nil, ErrLoginFailed
}

// BulkLine — одна распознанная строка списка учеников.
type BulkLine struct {
	LineNo    int
	FirstName string
	LastName  string
}

// BulkError — ошибка в конкретной строке списка.
type BulkError struct {
	LineNo int
	Text   string
	Reason string
}

func (e BulkError) Error() string {
	return fmt.Sprintf("строка %d («%s»): %s", e.LineNo, e.Text, e.Reason)
}

// ParseBulk разбирает список учеников. Поддерживаемые форматы строки:
//
//	Фамилия Имя [Отчество]
//	Фамилия,Имя  /  Фамилия;Имя  /  Фамилия<TAB>Имя  (CSV, Excel)
//
// Пустые строки и строка-заголовок («Фамилия,Имя») пропускаются.
func ParseBulk(text string) ([]BulkLine, []BulkError) {
	var lines []BulkLine
	var errs []BulkError
	for i, raw := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		lineNo := i + 1
		line := strings.TrimSpace(strings.TrimPrefix(raw, bom))
		if line == "" {
			continue
		}

		var fields []string
		if strings.ContainsAny(line, ",;\t") {
			fields = strings.FieldsFunc(line, func(r rune) bool { return r == ',' || r == ';' || r == '\t' })
			for j := range fields {
				fields[j] = cleanName(strings.Trim(fields[j], `"' `))
			}
		} else {
			fields = strings.Fields(line)
		}
		// убрать пустые CSV-ячейки
		nonEmpty := fields[:0]
		for _, f := range fields {
			if f != "" {
				nonEmpty = append(nonEmpty, f)
			}
		}
		fields = nonEmpty

		if len(fields) > 0 {
			head := strings.ToLower(fields[0])
			if head == "фамилия" || head == "lastname" || head == "last name" {
				continue
			}
		}
		if len(fields) < 2 {
			errs = append(errs, BulkError{LineNo: lineNo, Text: line, Reason: "нужны фамилия и имя"})
			continue
		}
		if utf8.RuneCountInString(fields[0]) > 50 || utf8.RuneCountInString(fields[1]) > 50 {
			errs = append(errs, BulkError{LineNo: lineNo, Text: line, Reason: "слишком длинное имя или фамилия"})
			continue
		}
		lines = append(lines, BulkLine{LineNo: lineNo, LastName: fields[0], FirstName: fields[1]})
	}
	if len(lines) > MaxBulkStudents {
		errs = append(errs, BulkError{Reason: fmt.Sprintf("за раз можно добавить не больше %d учеников", MaxBulkStudents)})
	}
	return lines, errs
}

// BulkCreate создаёт учеников из уже разобранного списка. При ошибке в середине
// возвращает тех, кого успел создать, и саму ошибку.
func (s *Students) BulkCreate(ctx context.Context, groupID bson.ObjectID, lines []BulkLine) ([]Credentials, error) {
	creds := make([]Credentials, 0, len(lines))
	for _, l := range lines {
		c, err := s.Create(ctx, NewStudent{FirstName: l.FirstName, LastName: l.LastName, GroupID: groupID})
		if err != nil {
			return creds, fmt.Errorf("строка %d: %w", l.LineNo, err)
		}
		creds = append(creds, *c)
	}
	return creds, nil
}

// ResetPassword генерирует новый пароль ученику и предлагает сменить его при входе.
func (s *Students) ResetPassword(ctx context.Context, id bson.ObjectID) (*Credentials, error) {
	u, err := s.users.ByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if u.Role != models.RoleStudent {
		return nil, repo.ErrNotFound
	}
	password := GeneratePassword()
	hash, err := HashPassword(password)
	if err != nil {
		return nil, err
	}
	if err := s.users.SetPassword(ctx, u.ID, hash, true); err != nil {
		return nil, err
	}
	c := &Credentials{UserID: u.ID, FirstName: u.FirstName, LastName: u.LastName, Login: u.Login, Password: password}
	if u.GroupID != nil {
		if g, err := s.groups.ByID(ctx, *u.GroupID); err == nil {
			c.GroupName = g.Name
		}
	}
	return c, nil
}

// CardsFor собирает карточки (без паролей) для уже существующих учеников.
func (s *Students) CardsFor(ctx context.Context, ids []bson.ObjectID) ([]Credentials, error) {
	users, err := s.users.ByIDs(ctx, ids)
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
	out := make([]Credentials, 0, len(users))
	for _, u := range users {
		if u.Role != models.RoleStudent {
			continue
		}
		c := Credentials{UserID: u.ID, FirstName: u.FirstName, LastName: u.LastName, Login: u.Login}
		if u.GroupID != nil {
			c.GroupName = names[*u.GroupID]
		}
		out = append(out, c)
	}
	return out, nil
}

// --- карточка ученика (этап 6) ---

const (
	maxCoinAdjust = 1000
	maxCommentLen = 200
)

var (
	ErrCoinAmount      = UserError(fmt.Sprintf("количество BCoin — целое число от -%d до %d, не ноль", maxCoinAdjust, maxCoinAdjust))
	ErrCommentRequired = UserError("напишите комментарий — за что начисление или списание")
	ErrCommentTooLong  = UserError(fmt.Sprintf("комментарий — не длиннее %d символов", maxCommentLen))
)

// Student — ученик по id (админ не считается учеником).
func (s *Students) Student(ctx context.Context, id bson.ObjectID) (*models.User, error) {
	u, err := s.users.ByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if u.Role != models.RoleStudent {
		return nil, repo.ErrNotFound
	}
	return u, nil
}

type EditStudent struct {
	FirstName string
	LastName  string
	Login     string
	GroupID   bson.ObjectID
}

// Update меняет имя, фамилию, логин и группу ученика.
func (s *Students) Update(ctx context.Context, id bson.ObjectID, in EditStudent) error {
	if _, err := s.Student(ctx, id); err != nil {
		return err
	}
	in.FirstName, in.LastName = cleanName(in.FirstName), cleanName(in.LastName)
	if in.FirstName == "" || in.LastName == "" {
		return ErrNameRequired
	}
	if utf8.RuneCountInString(in.FirstName) > 50 || utf8.RuneCountInString(in.LastName) > 50 {
		return ErrNameTooLong
	}
	login := NormalizeLogin(in.Login)
	if !loginRe.MatchString(login) {
		return ErrLoginInvalid
	}
	if in.GroupID.IsZero() {
		return ErrGroupRequired
	}
	if _, err := s.groups.ByID(ctx, in.GroupID); errors.Is(err, repo.ErrNotFound) {
		return ErrGroupNotFound
	} else if err != nil {
		return err
	}
	err := s.users.UpdateProfile(ctx, id, in.FirstName, in.LastName, login, in.GroupID)
	if errors.Is(err, repo.ErrDuplicate) {
		return ErrLoginTaken
	}
	return err
}

// AdjustCoins — ручная корректировка BCoin учителем (+/−) с комментарием в истории.
// Возвращает новый баланс.
func (s *Students) AdjustCoins(ctx context.Context, admin *models.User, id bson.ObjectID, amount int, comment string) (int, error) {
	comment = cleanName(comment)
	switch {
	case amount == 0 || amount < -maxCoinAdjust || amount > maxCoinAdjust:
		return 0, ErrCoinAmount
	case comment == "":
		return 0, ErrCommentRequired
	case utf8.RuneCountInString(comment) > maxCommentLen:
		return 0, ErrCommentTooLong
	}
	u, err := s.Student(ctx, id)
	if err != nil {
		return 0, err
	}
	now := time.Now().UTC()
	balance, err := s.users.AddCoins(ctx, id, amount, now)
	if errors.Is(err, repo.ErrNotEnoughCoins) {
		return 0, UserError(fmt.Sprintf("нельзя списать %d — у ученика только %d BCoin", -amount, u.Coins))
	}
	if err != nil {
		return 0, err
	}
	adminID := admin.ID
	return balance, s.progress.AddCoinTransaction(ctx, &models.CoinTransaction{
		UserID: id, Amount: amount, Reason: models.CoinReasonManual,
		Comment: comment, AdminID: &adminID, CreatedAt: now,
	})
}

// SetBlocked блокирует или разблокирует ученика. При блокировке все его сессии
// завершаются, а в лидербордах он больше не показывается.
func (s *Students) SetBlocked(ctx context.Context, id bson.ObjectID, blocked bool) error {
	if _, err := s.Student(ctx, id); err != nil {
		return err
	}
	if err := s.users.SetBlocked(ctx, id, blocked); err != nil {
		return err
	}
	if blocked {
		return s.sessions.DeleteByUser(ctx, id, "")
	}
	return nil
}

// Delete удаляет ученика вместе с сессиями, прогрессом, попытками и историей BCoin.
func (s *Students) Delete(ctx context.Context, id bson.ObjectID) error {
	if _, err := s.Student(ctx, id); err != nil {
		return err
	}
	if err := s.sessions.DeleteByUser(ctx, id, ""); err != nil {
		return err
	}
	if err := s.progress.DeleteForUser(ctx, id); err != nil {
		return err
	}
	return s.users.Delete(ctx, id)
}
