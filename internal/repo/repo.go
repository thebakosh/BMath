// Package repo — работа с коллекциями MongoDB.
package repo

import (
	"errors"

	"go.mongodb.org/mongo-driver/v2/mongo"
)

var (
	ErrNotFound  = errors.New("не найдено")
	ErrDuplicate = errors.New("уже существует")
)

// wrap переводит ошибки драйвера в ошибки пакета.
func wrap(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, mongo.ErrNoDocuments):
		return ErrNotFound
	case mongo.IsDuplicateKeyError(err):
		return ErrDuplicate
	}
	return err
}
