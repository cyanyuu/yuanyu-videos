package main

import (
	"errors"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func (a *App) setupStatus(c *gin.Context) {
	var setup SystemSetup
	if a.db.First(&setup, 1).Error != nil {
		fail(c, 503, "Setup status unavailable")
		return
	}
	response(c, 200, gin.H{"initialized": setup.Initialized})
}

func (a *App) initializeSetup(c *gin.Context) {
	var input struct {
		Username        string `json:"username"`
		Password        string `json:"password"`
		ConfirmPassword string `json:"confirmPassword"`
	}
	if !body(c, &input) {
		return
	}
	if a.authLimited(c, "initial-setup:"+c.ClientIP()) {
		return
	}
	username := strings.ToLower(strings.TrimSpace(input.Username))
	usernameValid := len(username) >= 3 && len(username) <= 64
	for _, r := range username {
		if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '.' || r == '_' || r == '-') {
			usernameValid = false
		}
	}
	if !usernameValid || !passwordValid(input.Password) {
		fail(c, 400, "Use a 3 to 64 character username and a password of 8 to 128 characters with letters, numbers, and symbols")
		return
	}
	if input.Password != input.ConfirmPassword {
		fail(c, 400, "Passwords do not match")
		return
	}
	token := randomToken()
	now := time.Now()
	user := User{Email: "admin:" + username, LoginName: &username, Password: passwordHash(input.Password), Verified: true, Admin: true}
	input.Password = ""
	input.ConfirmPassword = ""
	session := Session{ID: digest(token), AuthVersion: user.AuthVersion, CreatedAt: now, LastSeen: now, ExpiresAt: now.Add(7 * 24 * time.Hour)}
	err := a.db.Transaction(func(tx *gorm.DB) error {
		var setup SystemSetup
		if err := lockForUpdate(tx).First(&setup, 1).Error; err != nil {
			return err
		}
		if setup.Initialized {
			return errors.New("setup already completed")
		}
		var admins int64
		if err := tx.Model(&User{}).Where("admin = ?", true).Count(&admins).Error; err != nil {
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
		fail(c, 409, "Initial setup is already completed or unavailable")
		return
	}
	a.cookie(c, token, 7*24*3600)
	a.audit("initial_administrator_created", user.ID, c)
	response(c, 201, gin.H{"user": a.publicUser(c, user)})
}

func (a *App) administrator() gin.HandlerFunc {
	return func(c *gin.Context) {
		u := currentUser(c)
		if !u.Admin || strings.HasPrefix(u.Email, "yuanyu:") {
			fail(c, 403, "Administrator access required")
			c.Abort()
			return
		}
		c.Next()
	}
}

func (a *App) grantAdmin(email string) error {
	email, valid := emailAddress(email)
	if !valid {
		return errors.New("a verified local account email is required")
	}
	return a.db.Transaction(func(tx *gorm.DB) error {
		var u User
		if err := lockForUpdate(tx).Where("email = ? AND verified = ? AND disabled = ?", email, true, false).First(&u).Error; err != nil {
			return err
		}
		if u.Password == "" {
			return errors.New("a local password account is required")
		}
		if err := tx.Model(&u).Updates(map[string]any{"admin": true, "auth_version": gorm.Expr("auth_version + ?", 1)}).Error; err != nil {
			return err
		}
		return tx.Where("user_id = ?", u.ID).Delete(&Session{}).Error
	})
}

func (a *App) listUsers(c *gin.Context) {
	page, err := strconv.Atoi(c.DefaultQuery("page", "1"))
	if err != nil || page < 1 || page > int(^uint(0)>>1)/20 {
		fail(c, 400, "Invalid page")
		return
	}
	query := a.db.Model(&User{})
	if email := strings.TrimSpace(c.Query("email")); email != "" {
		query = query.Where("email = ? OR login_name = ?", email, strings.ToLower(email))
	}
	var total int64
	var users []User
	if query.Count(&total).Error != nil || query.Order("id DESC").Limit(20).Offset((page-1)*20).Find(&users).Error != nil {
		fail(c, 503, "User management unavailable")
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
	response(c, 200, gin.H{"users": items, "total": total, "page": page, "hasMore": int64((page-1)*20+len(items)) < total})
}

func (a *App) manageUser(c *gin.Context) {
	var input struct{ Action, CurrentPassword string }
	if !body(c, &input) {
		return
	}
	actor := currentUser(c)
	if a.authLimited(c, "admin:"+strconv.FormatUint(uint64(actor.ID), 10)) {
		return
	}
	if len(input.CurrentPassword) > 512 || !passwordMatch(actor.Password, input.CurrentPassword) {
		a.audit("admin_reauthentication_failed", actor.ID, c)
		fail(c, 403, "Current administrator password is incorrect")
		return
	}
	id, err := strconv.ParseUint(c.Param("id"), 10, 32)
	if err != nil || id == 0 || uint(id) == actor.ID {
		fail(c, 400, "Cannot manage this account")
		return
	}
	if input.Action != "enable" && input.Action != "disable" && input.Action != "revoke_sessions" {
		fail(c, 400, "Invalid user action")
		return
	}
	err = a.db.Transaction(func(tx *gorm.DB) error {
		// Recheck the actor inside the transaction, so a revoked session cannot authorize a queued action.
		var current User
		if err := lockForUpdate(tx).First(&current, actor.ID).Error; err != nil {
			return err
		}
		if current.Disabled || !current.Admin || current.AuthVersion != actor.AuthVersion {
			return errors.New("administrator session changed")
		}
		var target User
		if err := lockForUpdate(tx).First(&target, id).Error; err != nil {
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
		return tx.Where("user_id = ?", target.ID).Delete(&Session{}).Error
	})
	if err != nil {
		fail(c, 409, "User action rejected; reload and retry")
		return
	}
	slog.Info("user management event", "actor_user_id", actor.ID, "target_user_id", id, "action", input.Action, "ip", c.ClientIP())
	response(c, 200, gin.H{"message": "User updated"})
}
