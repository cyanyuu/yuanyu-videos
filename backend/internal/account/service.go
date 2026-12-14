package account

import (
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"log/slog"
	"net/http"
	"sync"
	"yuanyu-studio/backend/internal/config"
	"yuanyu-studio/backend/internal/httpx"
)

type Service struct {
	cfg        *config.Config
	db         *gorm.DB
	client     *http.Client
	rate       *httpx.Limiter
	mailMu     sync.Mutex
	mail       chan MailMessage
	identities sync.Map
}

// New 装配账号服务，登录态和邮件队列由此实例持有。
func New(cfg *config.Config, db *gorm.DB, client *http.Client, rate *httpx.Limiter, mail chan MailMessage) *Service {
	return &Service{cfg: cfg, db: db, client: client, rate: rate, mail: mail}
}

// Audit 记录与账号相关的审计事件。
func Audit(event string, id uint, c *gin.Context) {
	slog.Info("authentication event", "event", event, "user_id", id, "ip", c.ClientIP())
}
