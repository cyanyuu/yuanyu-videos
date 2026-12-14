package relay

import (
	"bytes"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"yuanyu-studio/backend/internal/common"
	"yuanyu-studio/backend/internal/database"
	"yuanyu-studio/backend/internal/httpx"
)

var videoPath = regexp.MustCompile(`^/v1/videos/[A-Za-z0-9_-]{1,200}(/content)?$`)

func allowedRelay(method, path string) bool {
	if method == http.MethodGet {
		return path == "/v1/models" || videoPath.MatchString(path)
	}
	if method != http.MethodPost {
		return false
	}
	switch path {
	case "/v1/images/generations", "/v1/images/edits", "/v1/chat/completions", "/v1/responses", "/v1/videos", "/v1/audio/speech":
		return true
	}
	return false
}
func (a *Service) Proxy(c *gin.Context) {
	requestPath := c.Param("path")
	if requestPath == "/v1/models" {
		defer func() {
			status := c.Writer.Status()
			if status >= 400 {
				code := "MODEL_LIST_FAILED"
				switch status {
				case 401, 403:
					code = "MODEL_LIST_AUTH"
				case 429:
					code = "MODEL_LIST_LIMITED"
				case 502, 504:
					code = "MODEL_LIST_CONNECTION"
				}
				event := database.ConfigurationError{Code: code, HTTPStatus: status, UserID: httpx.User(c).ID}
				if a.db.Create(&event).Error != nil {
					slog.Error("configuration error recording failed", "code", code)
				}
			}
		}()
	}
	if !allowedRelay(c.Request.Method, requestPath) || strings.ContainsAny(requestPath, "\\%") {
		httpx.Fail(c, 404, "Unsupported upstream endpoint")
		return
	}
	if origin := c.GetHeader("Origin"); origin != "" && origin != a.cfg.Origin {
		httpx.Fail(c, 403, "Origin rejected")
		return
	}
	key := c.GetHeader("X-API-Key")
	if key == "" {
		key = strings.TrimPrefix(c.GetHeader("Authorization"), "Bearer ")
	}
	if key == "" || len(key) > 1024 || strings.ContainsAny(key, "\r\n") {
		httpx.Fail(c, 401, "API key required")
		return
	}
	if !a.media.PrepareSubmission(c, key) {
		return
	}
	if a.rate.Limited("relay:"+c.ClientIP(), 120, time.Minute) {
		httpx.Fail(c, 429, "Too many requests")
		return
	}
	select {
	case a.slots <- struct{}{}:
		defer func() { <-a.slots }()
	default:
		httpx.Fail(c, 429, "Generation capacity reached; try again later")
		return
	}
	query, e := url.ParseQuery(c.Request.URL.RawQuery)
	if e != nil {
		httpx.Fail(c, 400, "Invalid query")
		return
	}
	for k := range query {
		if k != "after" && k != "limit" && k != "order" {
			httpx.Fail(c, 400, "Unsupported query")
			return
		}
	}
	modelAPIURL, err := a.ModelAPIURL()
	if err != nil {
		httpx.Fail(c, 503, "Model API settings unavailable")
		return
	}
	upstream := modelAPIURL + requestPath
	if len(query) > 0 {
		upstream += "?" + query.Encode()
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, a.cfg.VideoBytes+(1<<20))
	var requestBody io.Reader = c.Request.Body
	if c.Request.Method == http.MethodPost {
		data, err := io.ReadAll(c.Request.Body)
		if err != nil {
			httpx.Fail(c, 413, "Request too large")
			return
		}
		if err = validateRelayBody(data, c.GetHeader("Content-Type")); err != nil {
			httpx.Fail(c, 400, err.Error())
			return
		}
		requestBody = bytes.NewReader(data)
	}
	req, e := http.NewRequestWithContext(c.Request.Context(), c.Request.Method, upstream, requestBody)
	if e != nil {
		httpx.Fail(c, 400, "Invalid request")
		return
	}
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("Content-Type", c.GetHeader("Content-Type"))
	req.Header.Set("Accept", c.GetHeader("Accept"))
	if c.GetHeader("Range") != "" {
		req.Header.Set("Range", c.GetHeader("Range"))
	}
	res, e := a.client.Do(req)
	if e != nil {
		slog.Warn("model upstream request failed", "method", req.Method, "path", requestPath, "error", e)
		httpx.Fail(c, 502, "Upstream request failed")
		return
	}
	defer res.Body.Close()
	// Error payloads can echo bearer keys. Keep upstream status without relaying untrusted diagnostics.
	if res.StatusCode >= 300 {
		if res.StatusCode == http.StatusUnauthorized {
			httpx.JSON(c, res.StatusCode, gin.H{"error": gin.H{"code": "UPSTREAM_KEY_REJECTED", "message": "Yuanyu API rejected this model API key"}})
			return
		}
		body, _ := io.ReadAll(io.LimitReader(res.Body, 64<<10))
		var payload struct {
			Error struct {
				Message string `json:"message"`
				Code    string `json:"code"`
			} `json:"error"`
			Message string `json:"message"`
		}
		if common.Unmarshal(body, &payload) == nil {
			message := payload.Error.Message
			if message == "" {
				message = payload.Message
			}
			if message != "" && len(message) <= 512 {
				message = strings.ReplaceAll(message, key, "[redacted]")
				httpx.JSON(c, res.StatusCode, gin.H{"error": gin.H{"code": payload.Error.Code, "message": message}})
				return
			}
		}
		httpx.Fail(c, res.StatusCode, "Upstream rejected request; check model, key and account balance")
		return
	}
	// Video JSON responses carry task receipts and terminal states. Do not buffer streams or media.
	if c.Request.Method == http.MethodPost && requestPath == "/v1/videos" || c.Request.Method == http.MethodGet && videoPath.MatchString(requestPath) && !strings.HasSuffix(requestPath, "/content") {
		data, err := io.ReadAll(res.Body)
		if err != nil {
			httpx.Fail(c, 502, "Upstream request failed")
			return
		}
		if c.Request.Method == http.MethodPost {
			a.media.RecordTask(c, data)
		} else {
			a.media.FinishTask(httpx.User(c).ID, strings.TrimPrefix(requestPath, "/v1/videos/"), data)
		}
		c.Data(res.StatusCode, res.Header.Get("Content-Type"), data)
		return
	}
	for _, h := range []string{"Content-Type", "Content-Length", "Content-Range", "Accept-Ranges"} {
		if v := res.Header.Get(h); v != "" {
			c.Header(h, v)
		}
	}
	c.Status(res.StatusCode)
	buffer := make([]byte, 32<<10)
	for {
		n, readErr := res.Body.Read(buffer)
		if n > 0 {
			if _, e = c.Writer.Write(buffer[:n]); e != nil {
				return
			}
			c.Writer.Flush()
		}
		if readErr != nil {
			if readErr != io.EOF {
				return
			}
			break
		}
	}
}
