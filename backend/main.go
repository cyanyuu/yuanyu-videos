package main

import (
	"bufio"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

func main() {
	loadLocalEnv()
	if len(os.Args) > 1 && os.Args[1] == "--healthcheck" {
		client := http.Client{Timeout: 3 * time.Second}
		r, e := client.Get("http://127.0.0.1:" + env("PORT", "8080") + "/api/health")
		if e != nil {
			os.Exit(1)
		}
		r.Body.Close()
		if r.StatusCode != 200 {
			os.Exit(1)
		}
		return
	}
	cfg, e := configuration()
	if e != nil {
		slog.Error("configuration rejected", "error", e)
		os.Exit(1)
	}
	for _, dir := range []string{cfg.DataDir, filepath.Join(cfg.DataDir, "archives"), filepath.Join(cfg.DataDir, "staging")} {
		if e = os.MkdirAll(dir, 0700); e != nil {
			slog.Error("storage initialization failed")
			os.Exit(1)
		}
	}
	if e = loadPasswordBlocklist(cfg.PasswordBlocklist); e != nil {
		slog.Error("password blocklist unavailable")
		os.Exit(1)
	}
	db, e := openDatabase(cfg)
	if e != nil {
		slog.Error("database initialization failed")
		os.Exit(1)
	}
	sqlDB, _ := db.DB()
	defer sqlDB.Close()
	app := newApp(cfg, db)
	app.temporaryWake = make(chan struct{}, 1)
	if len(os.Args) > 1 && os.Args[1] == "--grant-admin" {
		if len(os.Args) != 3 || app.grantAdmin(os.Args[2]) != nil {
			slog.Error("admin grant failed; specify a verified, enabled local account email")
			os.Exit(1)
		}
		slog.Info("administrator granted; sign in again")
		return
	}
	if e = app.cleanFiles(); e != nil {
		slog.Error("storage recovery failed")
		os.Exit(1)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go app.maintainTemporaryMedia(ctx)
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case m := <-app.mail:
				if app.sendMail(m) != nil {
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
				_ = db.Where("expires_at < ?", now).Delete(&Challenge{}).Error
				_ = db.Where("expires_at < ? OR last_seen < ?", now, now.Add(-24*time.Hour)).Delete(&Session{}).Error
				app.identities.Range(func(key, value any) bool {
					switch pending := value.(type) {
					case *yuanyuIdentity:
						pending.mu.Lock()
						if now.After(pending.expiresAt) {
							app.identities.Delete(key)
						}
						pending.mu.Unlock()
					case yuanyuLinkChallenge:
						if now.After(pending.identity.expiresAt) {
							app.identities.Delete(key)
						}
					}
					return true
				})
			}
		}
	}()
	server := http.Server{Addr: cfg.Address, Handler: app.router(), ReadHeaderTimeout: 15 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 32 << 10}
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		_ = server.Shutdown(shutdown)
	}()
	slog.Info("Yuanyu Studio API started", "listen", cfg.Address, "database", cfg.Driver)
	if e = server.ListenAndServe(); e != nil && !errors.Is(e, http.ErrServerClosed) {
		slog.Error("server stopped unexpectedly")
		os.Exit(1)
	}
}

// Load local development settings without overriding variables supplied by the process or container.
func loadLocalEnv() {
	paths := []string{".env", filepath.Join("backend", ".env"), filepath.Join("deploy", "studio.env"), filepath.Join("..", "deploy", "studio.env")}
	for _, path := range paths {
		file, err := os.Open(path)
		if err != nil {
			continue
		}
		scanner := bufio.NewScanner(file)
		for scanner.Scan() {
			line := strings.TrimSpace(scanner.Text())
			if line == "" || strings.HasPrefix(line, "#") {
				continue
			}
			key, value, ok := strings.Cut(line, "=")
			key, value = strings.TrimSpace(key), strings.TrimSpace(value)
			if !ok || key == "" || os.Getenv(key) != "" {
				continue
			}
			value = strings.Trim(value, "\"'")
			_ = os.Setenv(key, value)
		}
		file.Close()
	}
}
