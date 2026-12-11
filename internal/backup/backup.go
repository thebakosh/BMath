// Package backup — выгрузка всей базы в один JSON-файл и восстановление из него.
// Atlas Free сам бэкапы не делает: раз в сутки бэкап делается автоматически (auto.go),
// плюс учитель может скачать файл через /admin/export.
package backup

import (
	"bufio"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"

	"bmath/internal/db"
)

// Collections — что попадает в бэкап. Сессии не нужны: после восстановления все войдут заново.
var Collections = []string{
	db.CollUsers, db.CollGroups, db.CollTopics, db.CollTasks,
	db.CollStatus, db.CollAttempts, db.CollCoins, db.CollAvatars,
}

const formatVersion = 1

// Export пишет все коллекции в w в формате:
//
//	{"app":"bmath","version":1,"exportedAt":"…","collections":{"users":[{…},…],…}}
//
// Документы — в MongoDB Extended JSON (relaxed): ObjectId и даты не теряют тип.
func Export(ctx context.Context, d *mongo.Database, w io.Writer) error {
	bw := bufio.NewWriter(w)
	fmt.Fprintf(bw, `{"app":"bmath","version":%d,"exportedAt":%q,"collections":{`, formatVersion, time.Now().UTC().Format(time.RFC3339))
	for i, name := range Collections {
		if i > 0 {
			bw.WriteString(",")
		}
		fmt.Fprintf(bw, "\n%q:[", name)
		cur, err := d.Collection(name).Find(ctx, bson.M{})
		if err != nil {
			return err
		}
		n := 0
		for cur.Next(ctx) {
			doc, err := bson.MarshalExtJSON(cur.Current, false, false)
			if err != nil {
				cur.Close(ctx)
				return err
			}
			if n > 0 {
				bw.WriteString(",")
			}
			bw.WriteString("\n")
			bw.Write(doc)
			n++
		}
		if err := cur.Err(); err != nil {
			cur.Close(ctx)
			return err
		}
		cur.Close(ctx)
		bw.WriteString("]")
	}
	bw.WriteString("\n}}\n")
	return bw.Flush()
}

// ErrNotEmpty — восстановление в непустую базу без replace.
var ErrNotEmpty = errors.New("в базе уже есть данные")

// Restore загружает бэкап. replace=false — только в пустые коллекции (безопасно);
// replace=true — сначала очищает коллекции из бэкапа. Возвращает число документов по коллекциям.
// Понимает и обычный JSON, и сжатый gzip (.json.gz из автобэкапа).
func Restore(ctx context.Context, d *mongo.Database, r io.Reader, replace bool) (map[string]int, error) {
	br := bufio.NewReader(r)
	if magic, _ := br.Peek(2); len(magic) == 2 && magic[0] == 0x1f && magic[1] == 0x8b {
		gz, err := gzip.NewReader(br)
		if err != nil {
			return nil, fmt.Errorf("распаковка gzip: %w", err)
		}
		defer gz.Close()
		r = gz
	} else {
		r = br
	}
	var file struct {
		App         string                       `json:"app"`
		Version     int                          `json:"version"`
		Collections map[string][]json.RawMessage `json:"collections"`
	}
	if err := json.NewDecoder(r).Decode(&file); err != nil {
		return nil, fmt.Errorf("чтение файла: %w", err)
	}
	if file.App != "bmath" || file.Version != formatVersion {
		return nil, fmt.Errorf("это не бэкап BMath версии %d", formatVersion)
	}

	known := map[string]bool{}
	for _, name := range Collections {
		known[name] = true
	}
	docs := map[string][]any{}
	for name, raws := range file.Collections {
		if !known[name] {
			return nil, fmt.Errorf("неизвестная коллекция %q", name)
		}
		for i, raw := range raws {
			var doc bson.D
			if err := bson.UnmarshalExtJSON(raw, false, &doc); err != nil {
				return nil, fmt.Errorf("%s[%d]: %w", name, i, err)
			}
			docs[name] = append(docs[name], doc)
		}
	}

	if !replace {
		for name := range file.Collections {
			n, err := d.Collection(name).CountDocuments(ctx, bson.M{})
			if err != nil {
				return nil, err
			}
			if n > 0 {
				return nil, fmt.Errorf("%w: коллекция %s не пустая (нужен флаг -replace)", ErrNotEmpty, name)
			}
		}
	}

	counts := map[string]int{}
	for _, name := range Collections {
		list, ok := docs[name]
		if !ok && file.Collections[name] == nil {
			continue
		}
		c := d.Collection(name)
		if replace {
			if _, err := c.DeleteMany(ctx, bson.M{}); err != nil {
				return counts, err
			}
		}
		for start := 0; start < len(list); start += 500 {
			end := min(start+500, len(list))
			if _, err := c.InsertMany(ctx, list[start:end]); err != nil {
				return counts, fmt.Errorf("%s: %w", name, err)
			}
		}
		counts[name] = len(list)
	}
	if replace {
		// сессии ссылаются на старых пользователей — проще всех разлогинить
		if _, err := d.Collection(db.CollSessions).DeleteMany(ctx, bson.M{}); err != nil {
			return counts, err
		}
	}
	return counts, db.EnsureIndexes(ctx, d)
}
