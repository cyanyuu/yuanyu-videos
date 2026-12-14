package relay

import (
	"gorm.io/gorm"
	"net/http"
	"yuanyu-studio/backend/internal/config"
	"yuanyu-studio/backend/internal/httpx"
	"yuanyu-studio/backend/internal/media"
)

type Service struct {
	cfg    *config.Config
	db     *gorm.DB
	client *http.Client
	rate   *httpx.Limiter
	media  *media.Service
	slots  chan struct{}
}

// New 装配模型转发服务，通过临时媒体服务更新视频任务对应的批次。
func New(cfg *config.Config, db *gorm.DB, client *http.Client, rate *httpx.Limiter, media *media.Service) *Service {
	return &Service{cfg: cfg, db: db, client: client, rate: rate, media: media, slots: make(chan struct{}, 8)}
}
