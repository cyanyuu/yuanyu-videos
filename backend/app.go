package main

import (
	"crypto/subtle"
	"crypto/tls"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/driver/mysql"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"gorm.io/gorm/logger"
	"gorm.io/gorm/schema"
	"yuanyu-studio/backend/internal/common"
)

type Config struct {
	TablePrefix                                            string
	TrustedProxies                                         []string
	PasswordBlocklist                                      string
	Origin, Address, Driver, DSN, DataDir                  string
	Development                                            bool
	Projects                                               int
	UserBytes, TotalBytes, ImageBytes, VideoBytes, MinFree int64
	SMTPHost, SMTPPort, SMTPUser, SMTPPassword, SMTPFrom   string
	SMTPSecurity                                           string
	APIKeyEncryptionKey                                    []byte
	TemporaryMediaServiceKey                               string
}

func env(k, d string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return d
}
func number(k string, d int64) int64 {
	n, e := strconv.ParseInt(env(k, strconv.FormatInt(d, 10)), 10, 64)
	if e != nil || n <= 0 {
		panic("invalid " + k)
	}
	return n
}
func configuration() (Config, error) {
	c := Config{Origin: env("APP_ORIGIN", "http://localhost:3000"), Address: ":" + env("PORT", "8080"), Driver: env("DATABASE_DRIVER", "sqlite"), DSN: env("DATABASE_DSN", "data/studio.db"), DataDir: env("DATA_DIR", "data"), Development: os.Getenv("DEVELOPMENT") == "true", Projects: int(number("MAX_CLOUD_PROJECTS", 5)), UserBytes: number("USER_STORAGE_MB", 50) << 20, TotalBytes: number("TOTAL_STORAGE_GB", 30) << 30, ImageBytes: number("IMAGE_MAX_MB", 20) << 20, VideoBytes: number("VIDEO_MAX_MB", 50) << 20, MinFree: number("MIN_FREE_DISK_GB", 20) << 30, SMTPHost: os.Getenv("SMTP_HOST"), SMTPPort: env("SMTP_PORT", "587"), SMTPUser: os.Getenv("SMTP_USER"), SMTPPassword: os.Getenv("SMTP_PASSWORD"), SMTPFrom: os.Getenv("SMTP_FROM")}
	c.PasswordBlocklist = os.Getenv("PASSWORD_BLOCKLIST_FILE")
	c.TemporaryMediaServiceKey = strings.TrimSpace(os.Getenv("TEMPORARY_MEDIA_SERVICE_KEY"))
	c.SMTPSecurity = env("SMTP_SECURITY", "starttls")
	encodedKey := strings.TrimSpace(os.Getenv("API_KEY_ENCRYPTION_KEY"))
	key, err := base64.StdEncoding.DecodeString(encodedKey)
	if err != nil || len(key) != 32 {
		return c, errors.New("API_KEY_ENCRYPTION_KEY must be configured as base64-encoded 32-byte key material")
	}
	c.APIKeyEncryptionKey = key
	if v := os.Getenv("TRUSTED_PROXIES"); v != "" {
		c.TrustedProxies = strings.Split(v, ",")
	}
	for _, proxy := range c.TrustedProxies {
		if net.ParseIP(strings.TrimSpace(proxy)) == nil {
			if _, _, err := net.ParseCIDR(strings.TrimSpace(proxy)); err != nil {
				return c, errors.New("invalid TRUSTED_PROXIES")
			}
		}
	}
	u, e := url.Parse(c.Origin)
	if e != nil || u.Host == "" || u.Path != "" || u.RawQuery != "" || u.Fragment != "" || u.User != nil {
		return c, errors.New("APP_ORIGIN must be an origin")
	}
	if u.Scheme != "https" && !(c.Development && u.Scheme == "http" && (u.Hostname() == "localhost" || u.Hostname() == "127.0.0.1")) {
		return c, errors.New("HTTPS is required outside localhost development")
	}
	return c, nil
}

type User struct {
	ID uint `gorm:"primaryKey" json:"id"`
	// Local accounts use an email; upstream accounts use a reserved provider:subject identity.
	Email       string    `gorm:"size:254;uniqueIndex" json:"email"`
	LoginName   *string   `gorm:"size:64;uniqueIndex" json:"-"`
	Password    string    `gorm:"size:512" json:"-"`
	AuthVersion uint      `json:"-"`
	Verified    bool      `json:"-"`
	Disabled    bool      `json:"-"`
	Admin       bool      `json:"-"`
	UsedBytes   int64     `json:"-"`
	CreatedAt   time.Time `json:"-"`
}
type SystemSetup struct {
	ID          uint `gorm:"primaryKey"`
	Initialized bool
}
type YuanyuAccount struct {
	ID       uint   `gorm:"primaryKey"`
	UserID   uint   `gorm:"uniqueIndex"`
	YuanyuID uint   `gorm:"uniqueIndex"`
	Username string `gorm:"size:100"`
	Email    string `gorm:"size:254"`
}
type EncryptedAPIKeys struct {
	UserID     uint   `gorm:"primaryKey"`
	Ciphertext string `gorm:"type:text;not null"`
	UpdatedAt  time.Time
}
type Session struct {
	AuthVersion                    uint
	ID                             string `gorm:"size:64;primaryKey"`
	UserID                         uint   `gorm:"index"`
	CreatedAt, LastSeen, ExpiresAt time.Time
}
type Challenge struct {
	PendingPassword string `gorm:"size:512"`
	ID              string `gorm:"size:64;primaryKey"`
	UserID          uint   `gorm:"index"`
	Kind            string `gorm:"size:16"`
	ExpiresAt       time.Time
}
type Project struct {
	ID        string    `gorm:"size:80;primaryKey" json:"id"`
	UserID    uint      `gorm:"index" json:"-"`
	Name      string    `gorm:"size:200" json:"name"`
	Revision  int64     `json:"revision"`
	Size      int64     `json:"size"`
	Filename  string    `gorm:"size:100" json:"-"`
	UpdatedAt time.Time `json:"updatedAt"`
}
type StorageQuota struct {
	ID        uint `gorm:"primaryKey"`
	UsedBytes int64
}

// Configuration failures contain fixed diagnostic codes only, never credentials or upstream bodies.
type ConfigurationError struct {
	ID         uint   `gorm:"primaryKey"`
	UserID     uint   `gorm:"index"`
	Code       string `gorm:"size:64"`
	HTTPStatus int
	CreatedAt  time.Time `gorm:"index"`
}
type throttleEntry struct {
	count int
	until time.Time
}
type App struct {
	mailMu        sync.Mutex
	temporaryMu   sync.Mutex
	temporaryWake chan struct{}
	cfg           Config
	db            *gorm.DB
	mu            sync.Mutex
	throttles     map[string]throttleEntry
	mail          chan mailMessage
	uploadSlots   chan struct{}
	relaySlots    chan struct{}
	relay         *http.Client
	identities    sync.Map
}

func lockForUpdate(tx *gorm.DB) *gorm.DB {
	if tx.Dialector.Name() == "sqlite" {
		return tx
	}
	return tx.Clauses(clause.Locking{Strength: "UPDATE"})
}
func openDatabase(c Config) (*gorm.DB, error) {
	var dial gorm.Dialector
	switch c.Driver {
	case "sqlite":
		dial = sqlite.Open(c.DSN)
	case "mysql":
		dial = mysql.Open(c.DSN)
	case "postgres":
		dial = postgres.Open(c.DSN)
	default:
		return nil, errors.New("invalid DATABASE_DRIVER")
	}
	db, e := gorm.Open(dial, &gorm.Config{Logger: logger.Default.LogMode(logger.Silent), NamingStrategy: schema.NamingStrategy{TablePrefix: c.TablePrefix}})
	if e != nil {
		return nil, e
	}
	sqlDB, e := db.DB()
	if e != nil {
		return nil, e
	}
	if c.Driver == "sqlite" {
		sqlDB.SetMaxOpenConns(1)
	} else {
		sqlDB.SetMaxOpenConns(10)
	}
	if e = db.AutoMigrate(&User{}, &YuanyuAccount{}, &EncryptedAPIKeys{}, &SystemSetup{}, &Session{}, &Challenge{}, &Project{}, &StorageQuota{}, &ConfigurationError{}); e != nil {
		return nil, e
	}
	var setup SystemSetup
	if e = db.First(&setup, 1).Error; errors.Is(e, gorm.ErrRecordNotFound) {
		var admins int64
		if e = db.Model(&User{}).Where("admin = ?", true).Count(&admins).Error; e != nil {
			return nil, e
		}
		if e = db.Create(&SystemSetup{ID: 1, Initialized: admins != 0}).Error; e != nil {
			return nil, e
		}
	} else if e != nil {
		return nil, e
	} else {
		var admins int64
		if e = db.Model(&User{}).Where("admin = ?", true).Count(&admins).Error; e != nil {
			return nil, e
		}
		if e = db.Model(&setup).Update("initialized", admins != 0).Error; e != nil {
			return nil, e
		}
	}
	e = db.Clauses(clause.OnConflict{DoNothing: true}).Create(&StorageQuota{ID: 1}).Error
	return db, e
}
func response(c *gin.Context, status int, v any) {
	b, e := common.Marshal(v)
	if e != nil {
		c.Status(500)
		return
	}
	c.Data(status, "application/json; charset=utf-8", b)
}
func fail(c *gin.Context, status int, message string) { response(c, status, gin.H{"error": message}) }
func body(c *gin.Context, v any) bool {
	if !strings.HasPrefix(c.GetHeader("Content-Type"), "application/json") {
		fail(c, 415, "JSON required")
		return false
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 16<<10)
	if common.DecodeJson(c.Request.Body, v) != nil {
		fail(c, 400, "Invalid request")
		return false
	}
	return true
}
func (a *App) limited(key string, maxCount int, window time.Duration) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	now := time.Now()
	if len(a.throttles) > 10000 {
		for k, v := range a.throttles {
			if now.After(v.until) {
				delete(a.throttles, k)
			}
		}
		if len(a.throttles) > 10000 {
			return true
		}
	}
	v := a.throttles[key]
	if now.After(v.until) {
		v = throttleEntry{until: now.Add(window)}
	}
	v.count++
	a.throttles[key] = v
	return v.count > maxCount
}
func (a *App) router() *gin.Engine {
	gin.SetMode(gin.ReleaseMode)
	r := gin.New()
	r.Use(gin.Recovery())
	_ = r.SetTrustedProxies(a.cfg.TrustedProxies)
	r.TrustedPlatform = ""
	r.RemoteIPHeaders = []string{"X-Real-IP"}
	r.Use(func(c *gin.Context) {
		c.Header("X-Content-Type-Options", "nosniff")
		c.Header("Referrer-Policy", "no-referrer")
		c.Header("Cache-Control", "no-store")
		if !a.cfg.Development {
			c.Header("Strict-Transport-Security", "max-age=31536000")
		}
		c.Next()
	})
	r.GET("/api/health", func(c *gin.Context) { response(c, 200, gin.H{"status": "ok"}) })
	api := r.Group("/api")
	api.Use(func(c *gin.Context) {
		if strings.HasPrefix(c.Request.URL.Path, "/api/setup/") || c.Request.URL.Path == "/api/setup" {
			c.Next()
			return
		}
		var setup SystemSetup
		if a.db.First(&setup, 1).Error != nil || !setup.Initialized {
			fail(c, 503, "Initial setup is required")
			c.Abort()
			return
		}
		c.Next()
	})
	api.Use(func(c *gin.Context) {
		if strings.HasPrefix(c.Request.URL.Path, "/api/temporary-media/service/") && a.cfg.TemporaryMediaServiceKey != "" && subtle.ConstantTimeCompare([]byte(c.GetHeader("X-Temporary-Media-Service-Key")), []byte(a.cfg.TemporaryMediaServiceKey)) == 1 {
			c.Next()
			return
		}
		if c.Request.Method == "GET" || c.Request.Method == "HEAD" {
			c.Next()
			return
		}
		if c.GetHeader("Origin") != a.cfg.Origin || c.GetHeader("Sec-Fetch-Site") == "cross-site" {
			fail(c, 403, "Origin rejected")
			c.Abort()
			return
		}
		if !strings.HasPrefix(c.Request.URL.Path, "/api/relay/") && c.GetHeader("X-Requested-With") != "YuanyuStudio" {
			fail(c, 403, "Request header required")
			c.Abort()
			return
		}
		c.Next()
	})
	api.GET("/setup/status", a.setupStatus)
	api.POST("/setup", a.initializeSetup)
	auth := api.Group("/auth")
	auth.POST("/login", a.loginYuanyu)
	auth.POST("/verify", a.verifyYuanyu)
	api.POST("/account/link/yuanyu", a.authenticated(), a.beginYuanyuLink)
	api.POST("/account/link/yuanyu/verify", a.authenticated(), a.verifyYuanyuLink)
	api.GET("/account/api-keys", a.authenticated(), a.getAPIKeys)
	api.PUT("/account/api-keys", a.authenticated(), a.saveAPIKeys)
	api.GET("/account/temporary-media-notice", a.authenticated(), a.temporaryNotice)
	api.PUT("/account/temporary-media-notice", a.authenticated(), a.temporaryNotice)
	api.POST("/temporary-media/:batch", a.authenticated(), a.uploadTemporaryMedia)
	api.POST("/temporary-media/service/:batch", a.serviceUploadTemporaryMedia)
	api.DELETE("/temporary-media/service/:batch/:token", a.serviceDeleteTemporaryMedia)
	api.GET("/temporary-media/:batch/:token", a.serveTemporaryMedia)
	api.HEAD("/temporary-media/:batch/:token", a.serveTemporaryMedia)
	api.GET("/network", a.authenticated(), a.proxySeedanceVideo)
	api.HEAD("/network", a.authenticated(), a.proxySeedanceVideo)
	auth.POST("/local/login", a.login)
	auth.POST("/local/register", a.register)
	auth.POST("/local/verify", a.verify)
	auth.POST("/local/forgot", a.forgot)
	auth.POST("/local/reset", a.reset)
	auth.GET("/me", a.authenticated(), a.me)
	auth.POST("/logout", a.authenticated(), a.logout)
	admin := api.Group("/admin", a.authenticated(), a.administrator())
	admin.GET("/users", a.listUsers)
	admin.POST("/users/:id", a.manageUser)
	admin.GET("/temporary-media", a.getTemporarySettings)
	admin.PUT("/temporary-media", a.saveTemporarySettings)
	admin.GET("/mail", a.getMailSettings)
	admin.PUT("/mail", a.saveMailSettings)
	admin.POST("/mail/test", a.testMailSettings)
	cloud := api.Group("/cloud", a.authenticated(), func(c *gin.Context) {
		if c.GetHeader("X-Studio-User") != strconv.FormatUint(uint64(currentUser(c).ID), 10) {
			fail(c, 409, "Account changed; reload this page")
			c.Abort()
			return
		}
		c.Next()
	})
	cloud.GET("/projects", a.projects)
	cloud.PUT("/projects/:id", a.upload)
	cloud.GET("/projects/:id", a.download)
	cloud.DELETE("/projects/:id", a.remove)
	api.Any("/relay/:user/*path", a.authenticated(), func(c *gin.Context) {
		if c.Param("user") != strconv.FormatUint(uint64(currentUser(c).ID), 10) {
			fail(c, 409, "Account changed; reload this page")
			return
		}
		a.proxy(c)
	})
	api.POST("/configuration-errors", a.authenticated(), func(c *gin.Context) {
		var in struct{ Code string }
		if !body(c, &in) {
			return
		}
		switch in.Code {
		case "MODEL_LIST_AUTH", "MODEL_LIST_LIMITED", "MODEL_LIST_CONNECTION", "MODEL_PROXY", "MODEL_LIST_FAILED", "KEY_STORAGE_FAILED", "KEY_DUPLICATE":
		default:
			fail(c, 400, "Invalid configuration error code")
			return
		}
		if a.limited("config-error:"+c.ClientIP(), 30, 15*time.Minute) {
			fail(c, 429, "Too many requests")
			return
		}
		event := ConfigurationError{Code: in.Code, UserID: currentUser(c).ID}
		if a.db.Create(&event).Error != nil {
			fail(c, 503, "Error recording unavailable")
			return
		}
		response(c, 201, gin.H{"id": event.ID})
	})
	return r
}
func (a *App) audit(event string, id uint, c *gin.Context) {
	slog.Info("authentication event", "event", event, "user_id", id, "ip", c.ClientIP())
}
func (a *App) limits() gin.H {
	return gin.H{"projects": a.cfg.Projects, "userBytes": a.cfg.UserBytes, "totalBytes": a.cfg.TotalBytes, "imageBytes": a.cfg.ImageBytes, "videoBytes": a.cfg.VideoBytes}
}
func (a *App) cleanFiles() error {
	staging, e := os.ReadDir(filepath.Join(a.cfg.DataDir, "staging"))
	if e != nil {
		return e
	}
	for _, entry := range staging {
		if !entry.IsDir() {
			if e = os.Remove(filepath.Join(a.cfg.DataDir, "staging", entry.Name())); e != nil {
				return e
			}
		}
	}
	return a.db.Transaction(func(tx *gorm.DB) error {
		var q StorageQuota
		if e := lockForUpdate(tx).First(&q, 1).Error; e != nil {
			return e
		}
		var ps []Project
		if e := tx.Find(&ps).Error; e != nil {
			return e
		}
		keep := map[string]bool{}
		for _, p := range ps {
			keep[p.Filename] = true
		}
		entries, e := os.ReadDir(filepath.Join(a.cfg.DataDir, "archives"))
		if e != nil {
			return e
		}
		for _, entry := range entries {
			if !entry.IsDir() && !keep[entry.Name()] {
				if e = os.Remove(filepath.Join(a.cfg.DataDir, "archives", entry.Name())); e != nil {
					return e
				}
			}
		}
		return nil
	})
}
func newApp(c Config, db *gorm.DB) *App {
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
	return &App{cfg: c, db: db, throttles: map[string]throttleEntry{}, mail: make(chan mailMessage, 64), uploadSlots: make(chan struct{}, 2), relaySlots: make(chan struct{}, 8), relay: &http.Client{Timeout: 600 * time.Second, Transport: transport, CheckRedirect: func(req *http.Request, via []*http.Request) error { return http.ErrUseLastResponse }}}
}

var errQuota = errors.New("Storage limit reached")
var errConflict = errors.New("Project changed; reload cloud copy")
var errMissing = errors.New("Project not found")

func projectError(c *gin.Context, e error) {
	switch {
	case errors.Is(e, errQuota):
		fail(c, 413, e.Error())
	case errors.Is(e, errConflict):
		fail(c, 409, e.Error())
	case errors.Is(e, errMissing):
		fail(c, 404, e.Error())
	default:
		fail(c, 500, "Storage unavailable")
	}
}
func (c Config) String() string { return fmt.Sprintf("%s (%s)", c.Address, c.Driver) }
