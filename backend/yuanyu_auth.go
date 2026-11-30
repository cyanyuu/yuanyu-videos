package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/cookiejar"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"yuanyu-studio/backend/internal/common"
)

const yuanyuOrigin = "https://yuanyuapi.cyanyuu.com"

var errYuanyuUnauthorized = errors.New("upstream authentication rejected")

type yuanyuUser struct {
	ID          uint   `json:"id"`
	Username    string `json:"username"`
	DisplayName string `json:"display_name"`
	Email       string `json:"email"`
	Status      int    `json:"status"`
}

// Upstream session credentials never leave this process. Restarting requires a new login.
type yuanyuIdentity struct {
	mu        sync.Mutex
	client    *http.Client
	access    string
	flow      string
	user      yuanyuUser
	expiresAt time.Time
}

type yuanyuLinkChallenge struct {
	identity *yuanyuIdentity
	userID   uint
	session  string
	version  uint
}

type yuanyuResult struct {
	Success bool `json:"success"`
	Data    struct {
		yuanyuUser
		User                yuanyuUser `json:"user"`
		AccessToken         string     `json:"access_token"`
		RequireVerification bool       `json:"require_verification"`
		RequireTwoFA        bool       `json:"require_2fa"`
		FlowToken           string     `json:"flow_token"`
		ExpiresAt           int64      `json:"expires_at"`
		Methods             []struct {
			Method    string `json:"method"`
			Available bool   `json:"available"`
		} `json:"methods"`
	} `json:"data"`
}

func (identity *yuanyuIdentity) request(ctx context.Context, method, path string, input any) (yuanyuResult, error) {
	var result yuanyuResult
	var body io.Reader
	if input != nil {
		data, err := common.Marshal(input)
		if err != nil {
			return result, err
		}
		body = bytes.NewReader(data)
	}
	request, err := http.NewRequestWithContext(ctx, method, yuanyuOrigin+path, body)
	if err != nil {
		return result, err
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Origin", yuanyuOrigin)
	request.Header.Set("User-Agent", "YuanyuStudio")
	if identity.access != "" {
		request.Header.Set("Authorization", "Bearer "+identity.access)
	}
	if identity.user.ID != 0 {
		request.Header.Set("New-Api-User", strconv.FormatUint(uint64(identity.user.ID), 10))
	}
	response, err := identity.client.Do(request)
	if err != nil {
		return result, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		if response.StatusCode == http.StatusUnauthorized || response.StatusCode == http.StatusForbidden {
			return result, errYuanyuUnauthorized
		}
		return result, errors.New("upstream authentication unavailable")
	}
	err = common.DecodeJson(response.Body, &result)
	if err != nil || !result.Success {
		return result, errYuanyuUnauthorized
	}
	return result, nil
}

func (identity *yuanyuIdentity) profile(ctx context.Context) (yuanyuResult, error) {
	profile, err := identity.request(ctx, http.MethodGet, "/api/user/self", nil)
	if !errors.Is(err, errYuanyuUnauthorized) || identity.access == "" {
		return profile, err
	}
	refreshed, err := identity.request(ctx, http.MethodPost, "/api/user/auth/refresh", gin.H{})
	if err != nil || refreshed.Data.User.ID != identity.user.ID || refreshed.Data.AccessToken == "" {
		return profile, errYuanyuUnauthorized
	}
	identity.access = refreshed.Data.AccessToken
	return identity.request(ctx, http.MethodGet, "/api/user/self", nil)
}

func (a *App) loginYuanyu(c *gin.Context) {
	var input struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if !body(c, &input) {
		return
	}
	input.Username = strings.TrimSpace(input.Username)
	if a.authLimited(c, input.Username) {
		return
	}
	if input.Username == "" || input.Password == "" {
		fail(c, 401, "Invalid username or password")
		return
	}
	jar, err := cookiejar.New(nil)
	if err != nil {
		fail(c, 503, "Sign in temporarily unavailable")
		return
	}
	client := *a.relay
	client.Jar = jar
	identity := &yuanyuIdentity{client: &client, expiresAt: time.Now().Add(7 * 24 * time.Hour)}
	result, err := identity.request(c.Request.Context(), http.MethodPost, "/api/user/login", input)
	input.Password = ""
	if err != nil {
		a.audit("yuanyu_login_failed", 0, c)
		fail(c, 401, "Invalid username or password, or Yuanyu sign-in verification is required")
		return
	}
	if result.Data.RequireVerification || result.Data.RequireTwoFA {
		identity.flow = result.Data.FlowToken
		identity.expiresAt = time.Now().Add(30 * time.Minute)
		if result.Data.ExpiresAt > 0 {
			identity.expiresAt = time.Unix(result.Data.ExpiresAt, 0)
		}
		if result.Data.RequireVerification {
			allowsCode := false
			for _, method := range result.Data.Methods {
				if method.Method == "2fa" && method.Available {
					allowsCode = true
				}
			}
			if !allowsCode {
				fail(c, 401, "This Yuanyu account requires a verification method unavailable in Studio")
				return
			}
		}
		a.setPendingIdentity(c, identity)
		response(c, 200, gin.H{"verificationRequired": true})
		return
	}
	a.completeYuanyuLogin(c, identity, result)
}

func (a *App) setPendingIdentity(c *gin.Context, identity *yuanyuIdentity) {
	if previous, err := c.Cookie(a.cookieName() + "_login"); err == nil {
		a.identities.Delete("pending:" + digest(previous))
	}
	token := randomToken()
	a.identities.Store("pending:"+digest(token), identity)
	http.SetCookie(c.Writer, &http.Cookie{Name: a.cookieName() + "_login", Value: token, Path: "/", HttpOnly: true, Secure: !a.cfg.Development, SameSite: http.SameSiteStrictMode})
}

func (a *App) verifyYuanyu(c *gin.Context) {
	var input struct{ Code string }
	if !body(c, &input) {
		return
	}
	token, _ := c.Cookie(a.cookieName() + "_login")
	if a.authLimited(c, "verification:"+digest(token)) {
		return
	}
	value, found := a.identities.LoadAndDelete("pending:" + digest(token))
	if !found {
		fail(c, 401, "Sign in required")
		return
	}
	identity := value.(*yuanyuIdentity)
	identity.mu.Lock()
	defer identity.mu.Unlock()
	if time.Now().After(identity.expiresAt) {
		fail(c, 401, "Sign in required")
		return
	}
	path := "/api/user/login/2fa"
	data := gin.H{"code": input.Code}
	if identity.flow != "" {
		path = "/api/user/login/verify"
		data["flow_token"] = identity.flow
		data["method"] = "2fa"
	}
	result, err := identity.request(c.Request.Context(), http.MethodPost, path, data)
	if err != nil || result.Data.RequireVerification || result.Data.RequireTwoFA {
		a.audit("yuanyu_verification_failed", 0, c)
		fail(c, 401, "Verification failed; sign in again")
		return
	}
	identity.expiresAt = time.Now().Add(7 * 24 * time.Hour)
	a.completeYuanyuLogin(c, identity, result)
}

func (a *App) beginYuanyuLink(c *gin.Context) {
	var input struct {
		CurrentPassword string `json:"currentPassword"`
		Username        string `json:"username"`
		Password        string `json:"password"`
	}
	if !body(c, &input) {
		return
	}
	user := currentUser(c)
	if a.authLimited(c, "yuanyu-link:"+strconv.FormatUint(uint64(user.ID), 10)) {
		return
	}
	if user.Password == "" || len(input.CurrentPassword) > 512 || !passwordMatch(user.Password, input.CurrentPassword) {
		a.audit("yuanyu_link_reauthentication_failed", user.ID, c)
		fail(c, 403, "Current account password is incorrect")
		return
	}
	input.Username = strings.TrimSpace(input.Username)
	if input.Username == "" || input.Password == "" {
		fail(c, 401, "Invalid username or password")
		return
	}
	jar, err := cookiejar.New(nil)
	if err != nil {
		fail(c, 503, "Sign in temporarily unavailable")
		return
	}
	client := *a.relay
	client.Jar = jar
	identity := &yuanyuIdentity{client: &client, expiresAt: time.Now().Add(10 * time.Minute)}
	result, err := identity.request(c.Request.Context(), http.MethodPost, "/api/user/login", gin.H{"username": input.Username, "password": input.Password})
	input.Password = ""
	if err != nil {
		a.audit("yuanyu_link_authentication_failed", user.ID, c)
		fail(c, 401, "Invalid username or password, or Yuanyu sign-in verification is required")
		return
	}
	if result.Data.RequireVerification || result.Data.RequireTwoFA {
		allowsCode := false
		for _, method := range result.Data.Methods {
			if method.Method == "2fa" && method.Available {
				allowsCode = true
			}
		}
		if result.Data.RequireVerification && !allowsCode {
			fail(c, 401, "This Yuanyu account requires a verification method unavailable in Studio")
			return
		}
		identity.flow = result.Data.FlowToken
		if result.Data.ExpiresAt > 0 {
			identity.expiresAt = time.Unix(result.Data.ExpiresAt, 0)
		}
		if previous, err := c.Cookie(a.cookieName() + "_link"); err == nil {
			a.identities.Delete("link:" + digest(previous))
		}
		token := randomToken()
		session := c.MustGet("session").(string)
		a.identities.Store("link:"+digest(token), yuanyuLinkChallenge{identity: identity, userID: user.ID, session: session, version: user.AuthVersion})
		http.SetCookie(c.Writer, &http.Cookie{Name: a.cookieName() + "_link", Value: token, Path: "/", HttpOnly: true, Secure: !a.cfg.Development, SameSite: http.SameSiteStrictMode, Expires: identity.expiresAt})
		response(c, 200, gin.H{"verificationRequired": true})
		return
	}
	a.completeYuanyuLink(c, identity, result, user, c.MustGet("session").(string))
}

func (a *App) verifyYuanyuLink(c *gin.Context) {
	var input struct {
		Code string `json:"code"`
	}
	if !body(c, &input) {
		return
	}
	user := currentUser(c)
	token, _ := c.Cookie(a.cookieName() + "_link")
	if a.authLimited(c, "yuanyu-link-verify:"+digest(token)) {
		return
	}
	value, found := a.identities.LoadAndDelete("link:" + digest(token))
	if !found {
		fail(c, 401, "Account link expired; start again")
		return
	}
	challenge := value.(yuanyuLinkChallenge)
	if challenge.userID != user.ID || challenge.session != c.MustGet("session").(string) || challenge.version != user.AuthVersion || time.Now().After(challenge.identity.expiresAt) {
		fail(c, 401, "Account link expired; start again")
		return
	}
	identity := challenge.identity
	identity.mu.Lock()
	defer identity.mu.Unlock()
	path := "/api/user/login/2fa"
	data := gin.H{"code": input.Code}
	if identity.flow != "" {
		path = "/api/user/login/verify"
		data["flow_token"] = identity.flow
		data["method"] = "2fa"
	}
	result, err := identity.request(c.Request.Context(), http.MethodPost, path, data)
	if err != nil || result.Data.RequireVerification || result.Data.RequireTwoFA {
		a.audit("yuanyu_link_verification_failed", user.ID, c)
		fail(c, 401, "Verification failed; restart account linking")
		return
	}
	a.completeYuanyuLink(c, identity, result, user, challenge.session)
}

func (a *App) completeYuanyuLink(c *gin.Context, identity *yuanyuIdentity, result yuanyuResult, user User, oldSession string) {
	identity.access = result.Data.AccessToken
	identity.user = result.Data.User
	if identity.user.ID == 0 {
		identity.user = result.Data.yuanyuUser
	}
	if identity.user.ID == 0 {
		fail(c, 401, "Yuanyu account verification failed")
		return
	}
	profile, err := identity.profile(c.Request.Context())
	if err != nil || profile.Data.ID != identity.user.ID || profile.Data.Status != 1 {
		fail(c, 401, "Yuanyu account verification failed")
		return
	}
	identity.user = profile.Data.yuanyuUser
	var linked YuanyuAccount
	err = a.db.Where("yuanyu_id = ?", identity.user.ID).First(&linked).Error
	if err == nil {
		fail(c, 409, "This Yuanyu account is already linked")
		return
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		fail(c, 503, "Account link unavailable")
		return
	}
	newToken := randomToken()
	now := time.Now()
	newSession := Session{ID: digest(newToken), UserID: user.ID, AuthVersion: user.AuthVersion, CreatedAt: now, LastSeen: now, ExpiresAt: now.Add(7 * 24 * time.Hour)}
	err = a.db.Transaction(func(tx *gorm.DB) error {
		var current User
		if err := lockForUpdate(tx).First(&current, user.ID).Error; err != nil {
			return err
		}
		if current.Password == "" || current.Disabled || !current.Verified || current.AuthVersion != user.AuthVersion {
			return errors.New("account changed")
		}
		var session Session
		if err := tx.Where("id = ? AND user_id = ? AND auth_version = ? AND expires_at > ?", oldSession, user.ID, user.AuthVersion, now).First(&session).Error; err != nil {
			return err
		}
		var existing YuanyuAccount
		if err := tx.Where("yuanyu_id = ? OR user_id = ?", identity.user.ID, user.ID).First(&existing).Error; err == nil {
			return errors.New("account identity already linked")
		} else if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		link := YuanyuAccount{UserID: user.ID, YuanyuID: identity.user.ID, Username: identity.user.Username, Email: identity.user.Email}
		if err := tx.Create(&link).Error; err != nil {
			return err
		}
		if err := tx.Where("user_id = ?", user.ID).Delete(&Session{}).Error; err != nil {
			return err
		}
		return tx.Create(&newSession).Error
	})
	if err != nil {
		fail(c, 409, "Account link could not be completed; reload and retry")
		return
	}
	if previous, err := c.Cookie(a.cookieName()); err == nil {
		a.identities.Delete(digest(previous))
	}
	a.cookie(c, newToken, 7*24*3600)
	http.SetCookie(c.Writer, &http.Cookie{Name: a.cookieName() + "_link", Value: "", Path: "/", MaxAge: -1, HttpOnly: true, Secure: !a.cfg.Development, SameSite: http.SameSiteStrictMode})
	a.audit("yuanyu_account_linked", user.ID, c)
	response(c, 200, gin.H{"message": "Yuanyu account linked"})
}

func (a *App) completeYuanyuLogin(c *gin.Context, identity *yuanyuIdentity, result yuanyuResult) {
	identity.access = result.Data.AccessToken
	identity.user = result.Data.User
	if identity.user.ID == 0 {
		identity.user = result.Data.yuanyuUser
	}
	if identity.user.ID == 0 {
		fail(c, 401, "Yuanyu sign-in did not complete")
		return
	}
	profile, err := identity.profile(c.Request.Context())
	if err != nil || profile.Data.ID != identity.user.ID || profile.Data.Status != 1 {
		fail(c, 401, "Yuanyu sign-in did not complete")
		return
	}
	identity.user = profile.Data.yuanyuUser
	// This reserved, non-email identity key binds only provider + immutable ID.
	// Never join accounts by a mutable or unverified upstream email address.
	key := "yuanyu:" + strconv.FormatUint(uint64(identity.user.ID), 10)
	var u User
	var linked YuanyuAccount
	err = a.db.Where("yuanyu_id = ?", identity.user.ID).First(&linked).Error
	if err == nil {
		err = a.db.First(&u, linked.UserID).Error
	}
	if errors.Is(err, gorm.ErrRecordNotFound) {
		u = User{Email: key, Verified: true}
		err = a.db.Clauses(clause.OnConflict{DoNothing: true}).Create(&u).Error
		if err == nil {
			u = User{}
			err = a.db.Where("email = ?", key).First(&u).Error
		}
	}
	if err != nil {
		fail(c, 503, "Sign in temporarily unavailable")
		return
	}
	if u.Disabled {
		fail(c, 401, "Sign in required")
		return
	}
	token := randomToken()
	now := time.Now()
	session := Session{ID: digest(token), UserID: u.ID, AuthVersion: u.AuthVersion, CreatedAt: now, LastSeen: now, ExpiresAt: identity.expiresAt}
	err = a.db.Transaction(func(tx *gorm.DB) error {
		if old, err := c.Cookie(a.cookieName()); err == nil {
			if err = tx.Where("id = ?", digest(old)).Delete(&Session{}).Error; err != nil {
				return err
			}
		}
		return tx.Create(&session).Error
	})
	if err != nil {
		fail(c, 503, "Sign in temporarily unavailable")
		return
	}
	if old, err := c.Cookie(a.cookieName()); err == nil {
		a.identities.Delete(digest(old))
	}
	a.identities.Store(session.ID, identity)
	a.cookie(c, token, 7*24*3600)
	http.SetCookie(c.Writer, &http.Cookie{Name: a.cookieName() + "_login", Value: "", Path: "/", MaxAge: -1, HttpOnly: true, Secure: !a.cfg.Development, SameSite: http.SameSiteStrictMode})
	a.audit("yuanyu_login_succeeded", u.ID, c)
	response(c, 200, gin.H{"user": a.publicUser(c, u)})
}

func (a *App) validateYuanyu(c *gin.Context, session string, user User) bool {
	value, found := a.identities.Load(session)
	if !found {
		return false
	}
	identity := value.(*yuanyuIdentity)
	identity.mu.Lock()
	defer identity.mu.Unlock()
	if time.Now().After(identity.expiresAt) {
		a.identities.Delete(session)
		return false
	}
	profile, err := identity.profile(c.Request.Context())
	if err != nil || profile.Data.Status != 1 || profile.Data.ID != identity.user.ID {
		return false
	}
	if user.Email != "yuanyu:"+strconv.FormatUint(uint64(profile.Data.ID), 10) {
		var linked YuanyuAccount
		if a.db.Where("user_id = ? AND yuanyu_id = ?", user.ID, profile.Data.ID).First(&linked).Error != nil {
			return false
		}
	}
	identity.user = profile.Data.yuanyuUser
	c.Set("yuanyu_user", identity.user)
	return true
}
