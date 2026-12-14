package account

import (
	"context"
	"log/slog"
	"time"
	"yuanyu-studio/backend/internal/database"
)

// StartBackground 启动邮件投递和过期认证记录清理。
func (a *Service) StartBackground(ctx context.Context) {
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case m := <-a.mail:
				if a.sendMail(m) != nil {
					slog.Error("account email delivery failed")
				}
			}
		}
	}()
	go func() {
		ticker := time.NewTicker(time.Hour)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case now := <-ticker.C:
				_ = a.db.Where("expires_at < ?", now).Delete(&database.Challenge{}).Error
				_ = a.db.Where("expires_at < ? OR last_seen < ?", now, now.Add(-24*time.Hour)).Delete(&database.Session{}).Error
				a.identities.Range(func(key, value any) bool {
					switch pending := value.(type) {
					case *yuanyuIdentity:
						pending.mu.Lock()
						if now.After(pending.expiresAt) {
							a.identities.Delete(key)
						}
						pending.mu.Unlock()
					case yuanyuLinkChallenge:
						if now.After(pending.identity.expiresAt) {
							a.identities.Delete(key)
						}
					}
					return true
				})
			}
		}
	}()
}
