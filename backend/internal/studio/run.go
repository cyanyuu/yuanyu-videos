package studio

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"
	"yuanyu-studio/backend/internal/account"
	"yuanyu-studio/backend/internal/config"
	"yuanyu-studio/backend/internal/database"
)

// Run 根据命令行参数执行维护命令或启动 Studio HTTP 服务。
func Run() {
	config.LoadLocalEnv()
	if len(os.Args) > 1 && os.Args[1] == "--healthcheck" {
		client := http.Client{Timeout: 3 * time.Second}
		r, e := client.Get("http://127.0.0.1:" + config.Env("PORT", "8080") + "/api/health")
		if e != nil {
			os.Exit(1)
		}
		r.Body.Close()
		if r.StatusCode != 200 {
			os.Exit(1)
		}
		return
	}
	cfg, e := config.Load()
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
	if e = account.LoadPasswordBlocklist(cfg.PasswordBlocklist); e != nil {
		slog.Error("password blocklist unavailable")
		os.Exit(1)
	}
	db, e := database.Open(cfg)
	if e != nil {
		slog.Error("database initialization failed")
		os.Exit(1)
	}
	sqlDB, _ := db.DB()
	defer sqlDB.Close()
	app := newApp(&cfg, db, nil, nil)
	if len(os.Args) > 1 && os.Args[1] == "--grant-admin" {
		if len(os.Args) != 3 || app.accounts.GrantAdmin(os.Args[2]) != nil {
			slog.Error("admin grant failed; specify a verified, enabled local account email")
			os.Exit(1)
		}
		slog.Info("administrator granted; sign in again")
		return
	}
	if e = app.projects.RecoverFiles(); e != nil {
		slog.Error("storage recovery failed")
		os.Exit(1)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	app.accounts.StartBackground(ctx)
	go app.media.Maintain(ctx)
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
