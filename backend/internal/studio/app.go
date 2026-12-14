package studio

import (
	"crypto/tls"
	"gorm.io/gorm"
	"net"
	"net/http"
	"time"
	"yuanyu-studio/backend/internal/account"
	"yuanyu-studio/backend/internal/config"
	"yuanyu-studio/backend/internal/httpx"
	"yuanyu-studio/backend/internal/media"
	"yuanyu-studio/backend/internal/projects"
	"yuanyu-studio/backend/internal/relay"
)

type App struct {
	cfg      *config.Config
	db       *gorm.DB
	rate     *httpx.Limiter
	accounts *account.Service
	projects *projects.Service
	media    *media.Service
	relay    *relay.Service
}

func newApp(cfg *config.Config, db *gorm.DB, client *http.Client, mail chan account.MailMessage) *App {
	if client == nil {
		transport := &http.Transport{
			Proxy:                 http.ProxyFromEnvironment,
			DialContext:           (&net.Dialer{Timeout: 30 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
			ForceAttemptHTTP2:     true,
			MaxIdleConns:          32,
			MaxIdleConnsPerHost:   8,
			IdleConnTimeout:       90 * time.Second,
			TLSClientConfig:       &tls.Config{MinVersion: tls.VersionTLS12, Renegotiation: tls.RenegotiateFreelyAsClient},
			TLSHandshakeTimeout:   15 * time.Second,
			ResponseHeaderTimeout: 600 * time.Second,
		}
		client = &http.Client{Timeout: 600 * time.Second, Transport: transport, CheckRedirect: func(req *http.Request, via []*http.Request) error { return http.ErrUseLastResponse }}
	}
	if mail == nil {
		mail = make(chan account.MailMessage, 64)
	}
	rate := &httpx.Limiter{}
	uploadSlots := make(chan struct{}, 2)
	accounts := account.New(cfg, db, client, rate, mail)
	temporaryMedia := media.New(cfg, db, client, accounts, uploadSlots)
	return &App{cfg: cfg, db: db, rate: rate, accounts: accounts, projects: projects.New(cfg, db, uploadSlots), media: temporaryMedia, relay: relay.New(cfg, db, client, rate, temporaryMedia)}
}
