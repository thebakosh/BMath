package backup

import (
	"bytes"
	"compress/gzip"
	"context"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"bmath/internal/config"
	"bmath/internal/db"
	"bmath/internal/mail"
)

const (
	KindAuto   = "auto"
	KindManual = "manual"

	// maxStored — бэкап больше этого в базе не хранится (лимит документа MongoDB — 16 МБ),
	// только уходит на почту.
	maxStored = 15 << 20
	// interval — как часто делать автобэкап.
	interval = 24 * time.Hour
)

// Stored — бэкап, сохранённый в коллекции backups. Data — gzip с тем же JSON, что и /admin/export.
type Stored struct {
	ID         bson.ObjectID `bson:"_id"`
	CreatedAt  time.Time     `bson:"createdAt"`
	Kind       string        `bson:"kind"`
	Size       int           `bson:"size"`
	Data       []byte        `bson:"data,omitempty"`
	InDB       bool          `bson:"inDb"`    // false — слишком большой, только на почте
	Emailed    bool          `bson:"emailed"` // ушёл на почту
	EmailError string        `bson:"emailError,omitempty"`
}

// Auto делает бэкапы по расписанию и по кнопке.
//
// Бесплатный Render усыпляет сервер без посетителей, поэтому «ровно в 3 ночи» не получится.
// Вместо этого раз в час проверяется, сколько прошло с последнего бэкапа: если сутки — делаем.
// Пока сайтом никто не пользуется, данные и не меняются, так что ничего не теряется.
type Auto struct {
	db   *mongo.Database
	c    *mongo.Collection
	keep int
	smtp config.SMTP
	to   []string
	loc  *time.Location
	mu   sync.Mutex
	now  func() time.Time
}

func NewAuto(d *mongo.Database, cfg *config.Config, loc *time.Location) *Auto {
	return &Auto{
		db: d, c: d.Collection(db.CollBackups), keep: cfg.BackupKeep,
		smtp: cfg.SMTP, to: cfg.BackupEmail, loc: loc, now: time.Now,
	}
}

// MailTo — адреса, куда уходят бэкапы; nil — почта не настроена.
func (a *Auto) MailTo() []string {
	if a.smtp.Host == "" {
		return nil
	}
	return a.to
}

func (a *Auto) Keep() int { return a.keep }

// FileName — имя файла бэкапа для скачивания и вложения.
func (a *Auto) FileName(t time.Time) string {
	return "bmath-backup-" + t.In(a.loc).Format("2006-01-02-1504") + ".json.gz"
}

// Run проверяет раз в час, не пора ли сделать бэкап. Блокирует до отмены ctx.
func (a *Auto) Run(ctx context.Context) {
	t := time.NewTimer(2 * time.Minute) // не мешаем старту сервера
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		if due, err := a.Due(ctx); err != nil {
			slog.Error("автобэкап: проверка", "err", err)
		} else if due {
			if st, err := a.Make(ctx, KindAuto); err != nil {
				slog.Error("автобэкап", "err", err)
			} else {
				slog.Info("автобэкап сделан", "size", st.Size, "emailed", st.Emailed, "emailError", st.EmailError)
			}
		}
		t.Reset(time.Hour)
	}
}

// Due — прошли ли сутки с последнего бэкапа (любого: автоматического или по кнопке).
func (a *Auto) Due(ctx context.Context) (bool, error) {
	var last Stored
	err := a.c.FindOne(ctx, bson.M{}, options.FindOne().
		SetSort(bson.D{{Key: "createdAt", Value: -1}}).
		SetProjection(bson.M{"createdAt": 1})).Decode(&last)
	if err == mongo.ErrNoDocuments {
		return true, nil
	}
	if err != nil {
		return false, err
	}
	// небольшой запас, чтобы бэкап не «уползал» каждый день на час вперёд
	return a.now().Sub(last.CreatedAt) >= interval-30*time.Minute, nil
}

// Make делает бэкап сейчас: сохраняет в базе, отправляет на почту (если настроена)
// и удаляет старые, оставляя последние keep.
func (a *Auto) Make(ctx context.Context, kind string) (*Stored, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	if err := Export(ctx, a.db, gz); err != nil {
		return nil, err
	}
	if err := gz.Close(); err != nil {
		return nil, err
	}
	now := a.now().UTC().Truncate(time.Millisecond)
	st := &Stored{ID: bson.NewObjectID(), CreatedAt: now, Kind: kind, Size: buf.Len()}
	if buf.Len() <= maxStored {
		st.Data, st.InDB = buf.Bytes(), true
	} else {
		slog.Warn("бэкап слишком большой для хранения в базе — только на почту", "size", buf.Len())
	}

	if to := a.MailTo(); len(to) > 0 {
		err := mail.Send(ctx, a.smtp, mail.Message{
			To:      to,
			Subject: "Бэкап BMath " + now.In(a.loc).Format("02.01.2006 15:04"),
			Body: fmt.Sprintf("Бэкап базы BMath от %s (%s).\n\n"+
				"Сохраните вложение — по нему можно восстановить всех учеников, задачи, прогресс и BCoin.\n"+
				"Как восстановить: docs/DEPLOY.md, раздел «Бэкапы».\n\n"+
				"В файле есть хеши паролей учеников — не пересылайте его посторонним.\n",
				now.In(a.loc).Format("02.01.2006 15:04"), humanSize(buf.Len())),
			Attachment: &mail.Attachment{Name: a.FileName(now), ContentType: "application/gzip", Data: buf.Bytes()},
		})
		st.Emailed = err == nil
		if err != nil {
			st.EmailError = err.Error()
		}
	}

	if _, err := a.c.InsertOne(ctx, st); err != nil {
		return nil, err
	}
	return st, a.prune(ctx)
}

func (a *Auto) prune(ctx context.Context) error {
	cur, err := a.c.Find(ctx, bson.M{}, options.Find().
		SetSort(bson.D{{Key: "createdAt", Value: -1}}).
		SetSkip(int64(a.keep)).
		SetProjection(bson.M{"_id": 1}))
	if err != nil {
		return err
	}
	var old []Stored
	if err := cur.All(ctx, &old); err != nil {
		return err
	}
	if len(old) == 0 {
		return nil
	}
	ids := make([]bson.ObjectID, len(old))
	for i, s := range old {
		ids[i] = s.ID
	}
	_, err = a.c.DeleteMany(ctx, bson.M{"_id": bson.M{"$in": ids}})
	return err
}

// List — сохранённые бэкапы, новые сверху (без содержимого).
func (a *Auto) List(ctx context.Context) ([]Stored, error) {
	cur, err := a.c.Find(ctx, bson.M{}, options.Find().
		SetSort(bson.D{{Key: "createdAt", Value: -1}}).
		SetProjection(bson.M{"data": 0}))
	if err != nil {
		return nil, err
	}
	var out []Stored
	return out, cur.All(ctx, &out)
}

// Get — бэкап с содержимым. mongo.ErrNoDocuments — нет такого.
func (a *Auto) Get(ctx context.Context, id bson.ObjectID) (*Stored, error) {
	var s Stored
	if err := a.c.FindOne(ctx, bson.M{"_id": id}).Decode(&s); err != nil {
		return nil, err
	}
	return &s, nil
}

// HumanSize — размер для показа: «12 КБ».
func (s Stored) HumanSize() string { return humanSize(s.Size) }

func humanSize(n int) string {
	switch {
	case n >= 1<<20:
		return fmt.Sprintf("%.1f МБ", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%d КБ", n/(1<<10))
	}
	return fmt.Sprintf("%d байт", n)
}
