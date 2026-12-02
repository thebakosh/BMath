// Package seed — начальные данные: учётная запись учителя (позже — стартовые темы и задачи).
package seed

import (
	"context"
	"log/slog"

	"bmath/internal/config"
	"bmath/internal/service"
)

// Run создаёт админа из ADMIN_LOGIN / ADMIN_PASSWORD, если его ещё нет.
func Run(ctx context.Context, cfg *config.Config, auth *service.Auth) error {
	if cfg.AdminPassword == "" {
		slog.Warn("ADMIN_PASSWORD не задан — админ не создаётся (если он уже есть в базе, всё в порядке)")
		return nil
	}
	created, err := auth.EnsureAdmin(ctx, cfg.AdminLogin, cfg.AdminPassword)
	if err != nil {
		return err
	}
	if created {
		slog.Info("создан админ", "login", cfg.AdminLogin)
	}
	return nil
}
