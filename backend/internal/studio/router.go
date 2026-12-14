package studio

import (
	"crypto/subtle"
	"github.com/gin-gonic/gin"

	"strconv"
	"strings"
	"time"
	"yuanyu-studio/backend/internal/database"
	"yuanyu-studio/backend/internal/httpx"
)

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
	r.GET("/api/health", func(c *gin.Context) { httpx.JSON(c, 200, gin.H{"status": "ok"}) })
	api := r.Group("/api")
	api.Use(func(c *gin.Context) {
		if strings.HasPrefix(c.Request.URL.Path, "/api/setup/") || c.Request.URL.Path == "/api/setup" {
			c.Next()
			return
		}
		var setup database.SystemSetup
		if a.db.First(&setup, 1).Error != nil || !setup.Initialized {
			httpx.Fail(c, 503, "Initial setup is required")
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
			httpx.Fail(c, 403, "Origin rejected")
			c.Abort()
			return
		}
		if !strings.HasPrefix(c.Request.URL.Path, "/api/relay/") && c.GetHeader("X-Requested-With") != "YuanyuStudio" {
			httpx.Fail(c, 403, "Request header required")
			c.Abort()
			return
		}
		c.Next()
	})
	api.GET("/setup/status", a.accounts.SetupStatus)
	api.POST("/setup", a.accounts.InitializeSetup)
	auth := api.Group("/auth")
	auth.POST("/login", a.accounts.LoginYuanyu)
	auth.POST("/verify", a.accounts.VerifyYuanyu)
	api.POST("/account/link/yuanyu", a.accounts.Authenticated(), a.accounts.BeginYuanyuLink)
	api.POST("/account/link/yuanyu/verify", a.accounts.Authenticated(), a.accounts.VerifyYuanyuLink)
	api.GET("/account/api-keys", a.accounts.Authenticated(), a.accounts.GetAPIKeys)
	api.PUT("/account/api-keys", a.accounts.Authenticated(), a.accounts.SaveAPIKeys)
	api.GET("/account/temporary-media-notice", a.accounts.Authenticated(), a.media.Notice)
	api.PUT("/account/temporary-media-notice", a.accounts.Authenticated(), a.media.Notice)
	api.POST("/temporary-media/:batch", a.accounts.Authenticated(), a.media.Upload)
	api.POST("/temporary-media/service/:batch", a.media.ServiceUpload)
	api.DELETE("/temporary-media/service/:batch/:token", a.media.ServiceDelete)
	api.GET("/temporary-media/:batch/:token", a.media.Serve)
	api.HEAD("/temporary-media/:batch/:token", a.media.Serve)
	api.GET("/network", a.accounts.Authenticated(), a.relay.ProxySeedanceVideo)
	api.HEAD("/network", a.accounts.Authenticated(), a.relay.ProxySeedanceVideo)
	auth.POST("/local/login", a.accounts.Login)
	auth.POST("/local/register", a.accounts.Register)
	auth.POST("/local/verify", a.accounts.Verify)
	auth.POST("/local/forgot", a.accounts.Forgot)
	auth.POST("/local/reset", a.accounts.Reset)
	auth.GET("/me", a.accounts.Authenticated(), a.accounts.Me)
	auth.POST("/logout", a.accounts.Authenticated(), a.accounts.Logout)
	admin := api.Group("/admin", a.accounts.Authenticated(), a.accounts.Administrator())
	admin.GET("/users", a.accounts.ListUsers)
	admin.POST("/users/:id", a.accounts.ManageUser)
	admin.GET("/temporary-media", a.media.GetSettings)
	admin.PUT("/temporary-media", a.media.SaveSettings)
	admin.GET("/mail", a.accounts.GetMailSettings)
	admin.PUT("/mail", a.accounts.SaveMailSettings)
	admin.POST("/mail/test", a.accounts.TestMailSettings)
	admin.GET("/model-api", a.getModelAPISettings)
	admin.PUT("/model-api", a.saveModelAPISettings)
	cloud := api.Group("/cloud", a.accounts.Authenticated(), func(c *gin.Context) {
		if c.GetHeader("X-Studio-User") != strconv.FormatUint(uint64(httpx.User(c).ID), 10) {
			httpx.Fail(c, 409, "Account changed; reload this page")
			c.Abort()
			return
		}
		c.Next()
	})
	cloud.GET("/projects", a.projects.List)
	cloud.PUT("/projects/:id", a.projects.Upload)
	cloud.GET("/projects/:id", a.projects.Download)
	cloud.DELETE("/projects/:id", a.projects.Remove)
	api.Any("/relay/:user/*path", a.accounts.Authenticated(), func(c *gin.Context) {
		if c.Param("user") != strconv.FormatUint(uint64(httpx.User(c).ID), 10) {
			httpx.Fail(c, 409, "Account changed; reload this page")
			return
		}
		a.relay.Proxy(c)
	})
	api.POST("/configuration-errors", a.accounts.Authenticated(), func(c *gin.Context) {
		var in struct{ Code string }
		if !httpx.DecodeJSON(c, &in) {
			return
		}
		switch in.Code {
		case "MODEL_LIST_AUTH", "MODEL_LIST_LIMITED", "MODEL_LIST_CONNECTION", "MODEL_PROXY", "MODEL_LIST_FAILED", "KEY_STORAGE_FAILED", "KEY_DUPLICATE":
		default:
			httpx.Fail(c, 400, "Invalid configuration error code")
			return
		}
		if a.rate.Limited("config-error:"+c.ClientIP(), 30, 15*time.Minute) {
			httpx.Fail(c, 429, "Too many requests")
			return
		}
		event := database.ConfigurationError{Code: in.Code, UserID: httpx.User(c).ID}
		if a.db.Create(&event).Error != nil {
			httpx.Fail(c, 503, "Error recording unavailable")
			return
		}
		httpx.JSON(c, 201, gin.H{"id": event.ID})
	})
	return r
}
