package httpx

import (
	"github.com/gin-gonic/gin"
	"net/http"
	"strings"
	"yuanyu-studio/backend/internal/common"
	"yuanyu-studio/backend/internal/database"
)

// JSON 按 Studio 接口格式发送 JSON 响应。
func JSON(c *gin.Context, status int, v any) {
	b, e := common.Marshal(v)
	if e != nil {
		c.Status(500)
		return
	}
	c.Data(status, "application/json; charset=utf-8", b)
}

// Fail 返回原有格式的接口错误。
func Fail(c *gin.Context, status int, message string) { JSON(c, status, gin.H{"error": message}) }

// DecodeJSON 读取普通 JSON 接口请求，沿用请求体大小限制。
func DecodeJSON(c *gin.Context, v any) bool {
	if !strings.HasPrefix(c.GetHeader("Content-Type"), "application/json") {
		Fail(c, 415, "JSON required")
		return false
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 16<<10)
	if common.DecodeJson(c.Request.Body, v) != nil {
		Fail(c, 400, "Invalid request")
		return false
	}
	return true
}

// User 读取认证中间件注入的用户。
func User(c *gin.Context) database.User { return c.MustGet("user").(database.User) }
