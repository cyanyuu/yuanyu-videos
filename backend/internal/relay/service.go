package relay

import (
	"errors"
	"gorm.io/gorm"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"yuanyu-studio/backend/internal/common"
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
	mu     sync.Mutex
}

const defaultModelAPIURL = "https://yuanyuapi.cyanyuu.com"

func (a *Service) ModelAPIURL() (string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	var value struct {
		URL string `json:"url"`
	}
	err := common.ReadPrivateJSON(filepath.Join(a.cfg.DataDir, "model-api-settings.json"), &value)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return defaultModelAPIURL, nil
		}
		return "", err
	}
	if value.URL == "" {
		return defaultModelAPIURL, nil
	}
	return value.URL, nil
}

func (a *Service) SaveModelAPIURL(value string) error {
	value = strings.TrimRight(strings.TrimSpace(value), "/")
	u, err := url.Parse(value)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.Path != "" || u.RawQuery != "" || u.Fragment != "" || u.User != nil {
		return errors.New("invalid model API URL")
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	return common.WritePrivateJSON(filepath.Join(a.cfg.DataDir, "model-api-settings.json"), struct {
		URL string `json:"url"`
	}{value})
}

// New 装配模型转发服务，通过临时媒体服务更新视频任务对应的批次。
func New(cfg *config.Config, db *gorm.DB, client *http.Client, rate *httpx.Limiter, media *media.Service) *Service {
	return &Service{cfg: cfg, db: db, client: client, rate: rate, media: media, slots: make(chan struct{}, 8)}
}
