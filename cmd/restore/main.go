// Команда restore загружает бэкап в MongoDB: файл из админки (/admin/export, .json)
// или автобэкап из письма / страницы «Бэкапы» (.json.gz — распакуется сам).
//
//	MONGO_URI=mongodb+srv://… go run ./cmd/restore -file bmath-backup.json
//	go run ./cmd/restore -file bmath-backup.json -replace   # перезаписать непустую базу
package main

import (
	"context"
	"flag"
	"fmt"
	"os"

	"bmath/internal/backup"
	"bmath/internal/config"
	"bmath/internal/db"
)

func main() {
	file := flag.String("file", "", "путь к бэкапу (.json или .json.gz)")
	replace := flag.Bool("replace", false, "очистить коллекции перед загрузкой (иначе — только в пустую базу)")
	flag.Parse()
	if *file == "" {
		flag.Usage()
		os.Exit(2)
	}
	if err := run(*file, *replace); err != nil {
		fmt.Fprintln(os.Stderr, "ошибка:", err)
		os.Exit(1)
	}
}

func run(path string, replace bool) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()

	ctx := context.Background()
	client, database, err := db.Connect(ctx, cfg.MongoURI, cfg.MongoDB)
	if err != nil {
		return err
	}
	defer client.Disconnect(ctx)

	counts, err := backup.Restore(ctx, database, f, replace)
	if err != nil {
		return err
	}
	fmt.Printf("Восстановлено в базу %q:\n", cfg.MongoDB)
	for _, name := range backup.Collections {
		fmt.Printf("  %-18s %d\n", name, counts[name])
	}
	return nil
}
