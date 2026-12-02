package service

// UserError — ошибка, которую можно показать пользователю как есть
// (неверный ввод, нарушение правил), в отличие от сбоев базы.
type UserError string

func (e UserError) Error() string { return string(e) }
