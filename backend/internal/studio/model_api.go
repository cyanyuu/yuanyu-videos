package studio

import (
	"github.com/gin-gonic/gin"
	"strings"
	"yuanyu-studio/backend/internal/account"
	"yuanyu-studio/backend/internal/httpx"
)

func (a *App) getModelAPISettings(c *gin.Context) {
	value, err := a.relay.ModelAPIURL()
	if err != nil {
		httpx.Fail(c, 503, "Model API settings unavailable")
		return
	}
	httpx.JSON(c, 200, gin.H{"url": value})
}

func (a *App) saveModelAPISettings(c *gin.Context) {
	var input struct {
		URL             string `json:"url"`
		CurrentPassword string `json:"currentPassword"`
	}
	if !httpx.DecodeJSON(c, &input) {
		return
	}
	u := httpx.User(c)
	if len(input.CurrentPassword) > 512 || !account.PasswordMatches(u.Password, input.CurrentPassword) {
		httpx.Fail(c, 403, "Current administrator password is incorrect")
		return
	}
	if err := a.relay.SaveModelAPIURL(strings.TrimSpace(input.URL)); err != nil {
		httpx.Fail(c, 400, "Invalid model API URL")
		return
	}
	httpx.JSON(c, 200, gin.H{"url": strings.TrimRight(strings.TrimSpace(input.URL), "/")})
}
