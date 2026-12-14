package account

import (
	"errors"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"yuanyu-studio/backend/internal/common"
	"yuanyu-studio/backend/internal/database"
	"yuanyu-studio/backend/internal/httpx"
)

func (a *Service) SetupStatus(c *gin.Context) {
	var setup database.SystemSetup
	if a.db.First(&setup, 1).Error != nil {
		httpx.Fail(c, 503, "Setup status unavailable")
		return
	}
	httpx.JSON(c, 200, gin.H{"initialized": setup.Initialized})
}

func (a *Service) InitializeSetup(c *gin.Context) {
	var input struct {
		Username        string `json:"username"`
		Password        string `json:"password"`
		ConfirmPassword string `json:"confirmPassword"`
	}
	if !httpx.DecodeJSON(c, &input) {
		return
	}
	if a.AuthLimited(c, "initial-setup:"+c.ClientIP()) {
		return
	}
	username := strings.ToLower(strings.TrimSpace(input.Username))
	usernameValid := len(username) >= 3 && len(username) <= 64
	for _, r := range username {
		if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '.' || r == '_' || r == '-') {
			usernameValid = false
		}
	}
	if !usernameValid || !PasswordValid(input.Password) {
		httpx.Fail(c, 400, "Use a 3 to 64 character username and a password of 8 to 128 characters with letters, numbers, and symbols")
		return
	}
	if input.Password != input.ConfirmPassword {
		httpx.Fail(c, 400, "Passwords do not match")
		return
	}
	token := common.RandomToken()
	now := time.Now()
	user := database.User{Email: "admin:" + username, LoginName: &username, Password: HashPassword(input.Password), Verified: true, Admin: true}
	input.Password = ""
	input.ConfirmPassword = ""
	session := database.Session{ID: common.Digest(token), AuthVersion: user.AuthVersion, CreatedAt: now, LastSeen: now, ExpiresAt: now.Add(7 * 24 * time.Hour)}
	err := a.db.Transaction(func(tx *gorm.DB) error {
		var setup database.SystemSetup
		if err := database.LockForUpdate(tx).First(&setup, 1).Error; err != nil {
			return err
		}
		if setup.Initialized {
			return errors.New("setup already completed")
		}
		var admins int64
		if err := tx.Model(&database.User{}).Where("admin = ?", true).Count(&admins).Error; err != nil {
			return err
		}
		if admins != 0 {
			return errors.New("an administrator already exists")
		}
		if err := tx.Create(&user).Error; err != nil {
			return err
		}
		session.UserID = user.ID
		if err := tx.Create(&session).Error; err != nil {
			return err
		}
		return tx.Model(&setup).Update("initialized", true).Error
	})
	if err != nil {
		httpx.Fail(c, 409, "Initial setup is already completed or unavailable")
		return
	}
	a.cookie(c, token, 7*24*3600)
	Audit("initial_administrator_created", user.ID, c)
	httpx.JSON(c, 201, gin.H{"user": a.publicUser(c, user)})
}

func (a *Service) Administrator() gin.HandlerFunc {
	return func(c *gin.Context) {
		u := httpx.User(c)
		if !u.Admin || strings.HasPrefix(u.Email, "yuanyu:") {
			httpx.Fail(c, 403, "Administrator access required")
			c.Abort()
			return
		}
		c.Next()
	}
}

func (a *Service) GrantAdmin(email string) error {
	email, valid := emailAddress(email)
	if !valid {
		return errors.New("a verified local account email is required")
	}
	return a.db.Transaction(func(tx *gorm.DB) error {
		var u database.User
		if err := database.LockForUpdate(tx).Where("email = ? AND verified = ? AND disabled = ?", email, true, false).First(&u).Error; err != nil {
			return err
		}
		if u.Password == "" {
			return errors.New("a local password account is required")
		}
		if err := tx.Model(&u).Updates(map[string]any{"admin": true, "auth_version": gorm.Expr("auth_version + ?", 1)}).Error; err != nil {
			return err
		}
		return tx.Where("user_id = ?", u.ID).Delete(&database.Session{}).Error
	})
}

func (a *Service) ListUsers(c *gin.Context) {
	page, err := strconv.Atoi(c.DefaultQuery("page", "1"))
	if err != nil || page < 1 || page > int(^uint(0)>>1)/20 {
		httpx.Fail(c, 400, "Invalid page")
		return
	}
	query := a.db.Model(&database.User{})
	if email := strings.TrimSpace(c.Query("email")); email != "" {
		query = query.Where("email = ? OR login_name = ?", email, strings.ToLower(email))
	}
	var total int64
	var users []database.User
	if query.Count(&total).Error != nil || query.Order("id DESC").Limit(20).Offset((page-1)*20).Find(&users).Error != nil {
		httpx.Fail(c, 503, "User management unavailable")
		return
	}
	items := make([]gin.H, 0, len(users))
	for _, u := range users {
		provider := "local"
		identity := u.Email
		if u.LoginName != nil {
			identity = *u.LoginName
		}
		if strings.HasPrefix(u.Email, "yuanyu:") {
			provider = "yuanyu"
		}
		items = append(items, gin.H{"id": u.ID, "identity": identity, "provider": provider, "verified": u.Verified, "disabled": u.Disabled, "admin": u.Admin, "usedBytes": u.UsedBytes})
	}
	httpx.JSON(c, 200, gin.H{"users": items, "total": total, "page": page, "hasMore": int64((page-1)*20+len(items)) < total})
}

func (a *Service) ManageUser(c *gin.Context) {
	var input struct{ Action, CurrentPassword string }
	if !httpx.DecodeJSON(c, &input) {
		return
	}
	actor := httpx.User(c)
	if a.AuthLimited(c, "admin:"+strconv.FormatUint(uint64(actor.ID), 10)) {
		return
	}
	if len(input.CurrentPassword) > 512 || !PasswordMatches(actor.Password, input.CurrentPassword) {
		Audit("admin_reauthentication_failed", actor.ID, c)
		httpx.Fail(c, 403, "Current administrator password is incorrect")
		return
	}
	id, err := strconv.ParseUint(c.Param("id"), 10, 32)
	if err != nil || id == 0 || uint(id) == actor.ID {
		httpx.Fail(c, 400, "Cannot manage this account")
		return
	}
	if input.Action != "enable" && input.Action != "disable" && input.Action != "revoke_sessions" {
		httpx.Fail(c, 400, "Invalid user action")
		return
	}
	err = a.db.Transaction(func(tx *gorm.DB) error {
		// Recheck the actor inside the transaction, so a revoked session cannot authorize a queued action.
		var current database.User
		if err := database.LockForUpdate(tx).First(&current, actor.ID).Error; err != nil {
			return err
		}
		if current.Disabled || !current.Admin || current.AuthVersion != actor.AuthVersion {
			return errors.New("administrator session changed")
		}
		var target database.User
		if err := database.LockForUpdate(tx).First(&target, id).Error; err != nil {
			return err
		}
		if target.Admin {
			return errors.New("administrators are managed from the server")
		}
		changes := map[string]any{"auth_version": gorm.Expr("auth_version + ?", 1)}
		if input.Action != "revoke_sessions" {
			changes["disabled"] = input.Action == "disable"
		}
		if err := tx.Model(&target).Updates(changes).Error; err != nil {
			return err
		}
		return tx.Where("user_id = ?", target.ID).Delete(&database.Session{}).Error
	})
	if err != nil {
		httpx.Fail(c, 409, "User action rejected; reload and retry")
		return
	}
	slog.Info("user management event", "actor_user_id", actor.ID, "target_user_id", id, "action", input.Action, "ip", c.ClientIP())
	httpx.JSON(c, 200, gin.H{"message": "User updated"})
}
