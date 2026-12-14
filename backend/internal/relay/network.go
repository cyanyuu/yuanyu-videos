package relay

import (
	"io"
	"net/http"
	"net/url"

	"github.com/gin-gonic/gin"
	"yuanyu-studio/backend/internal/httpx"
)

const seedanceVideoHost = "ark-acg-cn-beijing.tos-cn-beijing.volces.com"

func (a *Service) ProxySeedanceVideo(c *gin.Context) {
	target, err := url.Parse(c.Query("url"))
	if err != nil || target.Scheme != "https" || target.Hostname() != seedanceVideoHost || target.User != nil {
		httpx.Fail(c, http.StatusBadRequest, "Unsupported video URL")
		return
	}
	request, err := http.NewRequestWithContext(c.Request.Context(), c.Request.Method, target.String(), nil)
	if err != nil {
		httpx.Fail(c, http.StatusBadRequest, "Invalid video URL")
		return
	}
	for _, name := range []string{"Accept", "Range", "If-None-Match", "If-Modified-Since"} {
		if value := c.GetHeader(name); value != "" {
			request.Header.Set(name, value)
		}
	}
	response, err := a.client.Do(request)
	if err != nil {
		httpx.Fail(c, http.StatusBadGateway, "Video request failed")
		return
	}
	defer response.Body.Close()
	for _, name := range []string{"Content-Type", "Content-Length", "Content-Range", "Accept-Ranges", "ETag", "Last-Modified"} {
		if value := response.Header.Get(name); value != "" {
			c.Header(name, value)
		}
	}
	c.Status(response.StatusCode)
	if c.Request.Method == http.MethodHead {
		return
	}
	_, _ = io.Copy(c.Writer, response.Body)
}
