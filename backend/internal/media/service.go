package media

import (
	"gorm.io/gorm"
	"net/http"
	"regexp"
	"sync"
	"yuanyu-studio/backend/internal/account"
	"yuanyu-studio/backend/internal/config"
)

var videoTaskID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,200}$`)

type Service struct {
	cfg         *config.Config
	db          *gorm.DB
	client      *http.Client
	accounts    *account.Service
	mu          sync.Mutex
	wake        chan struct{}
	uploadSlots chan struct{}
}

// New 装配临时媒体服务，批次状态和后台清理由同一实例管理。
func New(cfg *config.Config, db *gorm.DB, client *http.Client, accounts *account.Service, uploadSlots chan struct{}) *Service {
	return &Service{cfg: cfg, db: db, client: client, accounts: accounts, wake: make(chan struct{}, 1), uploadSlots: uploadSlots}
}
