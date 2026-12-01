package main

import (
	"bufio"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/tls"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"mime"
	"net"
	"net/http"
	"net/mail"
	"net/smtp"
	"net/url"
	"os"

	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/gin-gonic/gin"
	"golang.org/x/crypto/argon2"
	"gorm.io/gorm"
)

func randomToken() string {
	b := make([]byte, 32)
	if _, e := rand.Read(b); e != nil {
		panic(e)
	}
	return base64.RawURLEncoding.EncodeToString(b)
}
func digest(s string) string { sum := sha256.Sum256([]byte(s)); return hex.EncodeToString(sum[:]) }
func passwordHash(password string) string {
	salt := make([]byte, 16)
	if _, e := rand.Read(salt); e != nil {
		panic(e)
	}
	h := argon2.IDKey([]byte(password), salt, 2, 19*1024, 1, 32)
	return "$argon2id$v=19$m=19456,t=2,p=1$" + base64.RawStdEncoding.EncodeToString(salt) + "$" + base64.RawStdEncoding.EncodeToString(h)
}
func passwordMatch(encoded, password string) bool {
	parts := strings.Split(encoded, "$")
	if len(parts) != 6 {
		return false
	}
	salt, e := base64.RawStdEncoding.DecodeString(parts[4])
	if e != nil {
		return false
	}
	want, e := base64.RawStdEncoding.DecodeString(parts[5])
	if e != nil || len(want) != 32 {
		return false
	}
	actual := argon2.IDKey([]byte(password), salt, 2, 19*1024, 1, 32)
	return subtle.ConstantTimeCompare(actual, want) == 1
}

var dummyPassword = passwordHash("unavailable-account-dummy-password")

var passwordBlocklist = map[string]bool{}

func loadPasswordBlocklist(filename string) error {
	if filename == "" {
		return nil
	}
	f, e := os.Open(filename)
	if e != nil {
		return e
	}
	defer f.Close()
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 1024), 1024)
	for scanner.Scan() {
		passwordBlocklist[strings.ToLower(scanner.Text())] = true
	}
	return scanner.Err()
}
func passwordValid(p string) bool {
	if passwordBlocklist[strings.ToLower(p)] {
		return false
	}
	runes := []rune(p)
	if len(runes) > 0 && strings.Count(p, string(runes[0])) == len(runes) {
		return false
	}
	n := utf8.RuneCountInString(p)
	if n < 8 || n > 128 || len(p) > 512 {
		return false
	}
	var letter, digit, symbol bool
	for _, r := range runes {
		letter = letter || unicode.IsLetter(r)
		digit = digit || unicode.IsDigit(r)
		symbol = symbol || unicode.IsPunct(r) || unicode.IsSymbol(r)
	}
	if !letter || !digit || !symbol {
		return false
	}
	switch strings.ToLower(p) {
	case "passwordpassword", "123456789012345", "qwertyuiopasdfgh", "password123456789", "thisisapassword", "letmeinletmeinletmein":
		return false
	}
	return true
}
func emailAddress(s string) (string, bool) {
	s = strings.ToLower(strings.TrimSpace(s))
	m, e := mail.ParseAddress(s)
	return s, e == nil && m.Address == s && len(s) <= 254 && !strings.ContainsAny(s, "\r\n")
}

type credentials struct{ Email, Password, Token string }
type mailMessage struct{ Email, Subject, Text string }

func (a *App) sendMail(m mailMessage) error {
	settings, err := a.mailSettings()
	if err != nil {
		return err
	}
	return deliverMail(settings, m)
}

func deliverMail(settings mailSettings, m mailMessage) error {
	if settings.Host == "" || settings.From == "" {
		return errors.New("mail not configured")
	}
	from, e := mail.ParseAddress(settings.From)
	if e != nil || strings.ContainsAny(settings.From, "\r\n") {
		return errors.New("invalid sender")
	}
	recipient, valid := emailAddress(m.Email)
	if !valid || strings.ContainsAny(m.Subject, "\r\n") {
		return errors.New("invalid mail headers")
	}
	if settings.Security != "tls" && settings.Security != "starttls" {
		return errors.New("SMTP encryption is required")
	}
	conn, e := net.DialTimeout("tcp", net.JoinHostPort(settings.Host, settings.Port), 15*time.Second)
	if e != nil {
		return e
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(30 * time.Second))
	tlsConfig := &tls.Config{ServerName: settings.Host, MinVersion: tls.VersionTLS12}
	if settings.Security == "tls" {
		secured := tls.Client(conn, tlsConfig)
		if e = secured.Handshake(); e != nil {
			return e
		}
		conn = secured
	}
	client, e := smtp.NewClient(conn, settings.Host)
	if e != nil {
		return e
	}
	defer client.Close()
	if settings.Security == "starttls" {
		if ok, _ := client.Extension("STARTTLS"); !ok {
			return errors.New("SMTP requires STARTTLS")
		}
		if e = client.StartTLS(tlsConfig); e != nil {
			return e
		}
	}
	if settings.Username != "" {
		if e = client.Auth(smtp.PlainAuth("", settings.Username, settings.Password, settings.Host)); e != nil {
			return e
		}
	}
	if e = client.Mail(from.Address); e != nil {
		return e
	}
	if e = client.Rcpt(recipient); e != nil {
		return e
	}
	w, e := client.Data()
	if e != nil {
		return e
	}
	_, e = fmt.Fprintf(w, "From: %s\r\nTo: %s\r\nSubject: %s\r\nMIME-Version: 1.0\r\nContent-Type: text/plain; charset=UTF-8\r\n\r\n%s", from.String(), recipient, mime.QEncoding.Encode("UTF-8", m.Subject), m.Text)
	if e != nil {
		return e
	}
	if e = w.Close(); e != nil {
		return e
	}
	return client.Quit()
}
func (a *App) issueChallenge(tx *gorm.DB, u User, kind string, pendingPassword string) (mailMessage, error) {
	token := randomToken()
	if e := tx.Where("user_id = ? AND kind = ?", u.ID, kind).Delete(&Challenge{}).Error; e != nil {
		return mailMessage{}, e
	}
	ch := Challenge{ID: digest(token), UserID: u.ID, Kind: kind, PendingPassword: pendingPassword, ExpiresAt: time.Now().Add(30 * time.Minute)}
	if e := tx.Create(&ch).Error; e != nil {
		return mailMessage{}, e
	}
	return mailMessage{Email: u.Email, Subject: "Yuanyu Studio account verification", Text: "Open Yuanyu Studio to continue:\n" + a.cfg.Origin + "/account#action=" + kind + "&token=" + url.QueryEscape(token) + "\nThis link expires in 30 minutes. If you did not request it, ignore this email."}, nil
}
func (a *App) authLimited(c *gin.Context, email string) bool {
	if a.limited("auth-ip:"+c.ClientIP(), 30, 15*time.Minute) || a.limited("auth-account:"+digest(email), 10, 15*time.Minute) {
		fail(c, 429, "Too many attempts; try again later")
		return true
	}
	return false
}
func (a *App) queueMail(c *gin.Context, m mailMessage) bool {
	select {
	case a.mail <- m:
		return true
	default:
		fail(c, 503, "Email temporarily unavailable")
		return false
	}
}
func (a *App) register(c *gin.Context) {
	var in credentials
	if !body(c, &in) {
		return
	}
	email, valid := emailAddress(in.Email)
	if !valid || !passwordValid(in.Password) {
		fail(c, 400, "Use a valid email and a password of 8 to 128 characters with letters, numbers, and symbols")
		return
	}
	if a.authLimited(c, email) {
		return
	}
	settings, mailErr := a.mailSettings()
	if mailErr != nil || settings.Host == "" || settings.From == "" {
		fail(c, 503, "Email service not configured")
		return
	}
	hash := passwordHash(in.Password)
	var message mailMessage
	e := a.db.Transaction(func(tx *gorm.DB) error {
		var u User
		e := lockForUpdate(tx).Where("email = ?", email).First(&u).Error
		if errors.Is(e, gorm.ErrRecordNotFound) {
			u = User{Email: email, Password: dummyPassword}
			if e = tx.Create(&u).Error; e != nil {
				return e
			}
		} else if e != nil {
			return e
		}
		if u.Verified {
			return nil
		}
		var err error
		message, err = a.issueChallenge(tx, u, "verify", hash)
		return err
	})
	if e != nil {
		fail(c, 503, "Registration temporarily unavailable")
		return
	}
	if message.Email != "" && !a.queueMail(c, message) {
		return
	}
	a.audit("registration_requested", 0, c)
	response(c, 202, gin.H{"message": "If eligible, a verification email has been sent"})
}
func (a *App) verify(c *gin.Context) { a.consumeChallenge(c, "verify") }
func (a *App) reset(c *gin.Context)  { a.consumeChallenge(c, "reset") }
func (a *App) consumeChallenge(c *gin.Context, kind string) {
	var in credentials
	if !body(c, &in) {
		return
	}
	if len(in.Token) != 43 || (kind == "reset" && !passwordValid(in.Password)) {
		fail(c, 400, "Invalid or expired link")
		return
	}
	if a.authLimited(c, digest(in.Token)) {
		return
	}
	hash := ""
	if kind == "reset" {
		hash = passwordHash(in.Password)
	}
	var userID uint
	e := a.db.Transaction(func(tx *gorm.DB) error {
		var initial Challenge
		if e := tx.Where("id = ? AND kind = ?", digest(in.Token), kind).First(&initial).Error; e != nil {
			return e
		}
		var owner User
		if e := lockForUpdate(tx).First(&owner, initial.UserID).Error; e != nil {
			return e
		}
		var ch Challenge
		if e := lockForUpdate(tx).Where("id = ? AND kind = ? AND expires_at > ?", digest(in.Token), kind, time.Now()).First(&ch).Error; e != nil {
			return e
		}
		result := tx.Where("id = ? AND kind = ?", ch.ID, kind).Delete(&Challenge{})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return errors.New("consumed")
		}
		userID = ch.UserID
		if kind == "verify" {
			if owner.Verified || ch.PendingPassword == "" {
				return errors.New("invalid verification")
			}
			return tx.Model(&owner).Updates(map[string]any{"verified": true, "password": ch.PendingPassword, "auth_version": gorm.Expr("auth_version + ?", 1)}).Error
		}
		if e := tx.Model(&User{}).Where("id = ?", ch.UserID).Updates(map[string]any{"password": hash, "auth_version": gorm.Expr("auth_version + ?", 1)}).Error; e != nil {
			return e
		}
		return tx.Where("user_id = ?", ch.UserID).Delete(&Session{}).Error
	})
	if e != nil {
		fail(c, 400, "Invalid or expired link")
		return
	}
	a.audit(kind+"_completed", userID, c)
	response(c, 200, gin.H{"message": "Account updated; please sign in"})
}
func (a *App) forgot(c *gin.Context) {
	var in credentials
	if !body(c, &in) {
		return
	}
	email, valid := emailAddress(in.Email)
	if !valid {
		fail(c, 400, "Invalid email")
		return
	}
	if a.authLimited(c, email) {
		return
	}
	settings, mailErr := a.mailSettings()
	if mailErr != nil || settings.Host == "" || settings.From == "" {
		fail(c, 503, "Email service not configured")
		return
	}
	var message mailMessage
	e := a.db.Transaction(func(tx *gorm.DB) error {
		var u User
		if e := lockForUpdate(tx).Where("email = ? AND verified = ?", email, true).First(&u).Error; e != nil {
			if errors.Is(e, gorm.ErrRecordNotFound) {
				return nil
			}
			return e
		}
		var e error
		message, e = a.issueChallenge(tx, u, "reset", "")
		return e
	})
	if e != nil {
		fail(c, 503, "Email temporarily unavailable")
		return
	}
	if message.Email != "" && !a.queueMail(c, message) {
		return
	}
	a.audit("password_reset_requested", 0, c)
	response(c, 202, gin.H{"message": "If eligible, a recovery email has been sent"})
}
func (a *App) cookieName() string {
	if a.cfg.Development {
		return "yuanyu_session"
	}
	return "__Host-yuanyu_session"
}
func (a *App) cookie(c *gin.Context, value string, maxAge int) {
	http.SetCookie(c.Writer, &http.Cookie{Name: a.cookieName(), Value: value, Path: "/", MaxAge: maxAge, HttpOnly: true, Secure: !a.cfg.Development, SameSite: http.SameSiteStrictMode})
}
func (a *App) login(c *gin.Context) {
	var in credentials
	if !body(c, &in) {
		return
	}
	account := strings.ToLower(strings.TrimSpace(in.Email))
	if a.authLimited(c, account) {
		return
	}
	if len(in.Password) > 512 {
		fail(c, 401, "Invalid email or password")
		return
	}
	var u User
	identity, isEmail := emailAddress(account)
	var e error
	if isEmail {
		e = a.db.Where("email = ?", identity).First(&u).Error
	} else {
		usernameValid := len(account) >= 3 && len(account) <= 64
		for _, r := range account {
			if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '.' || r == '_' || r == '-') {
				usernameValid = false
			}
		}
		if usernameValid {
			e = a.db.Where("login_name = ?", account).First(&u).Error
		} else {
			e = gorm.ErrRecordNotFound
		}
	}
	hash := u.Password
	if e != nil {
		hash = dummyPassword
	}
	match := passwordMatch(hash, in.Password)
	if e != nil || !match || !u.Verified || u.Disabled {
		a.audit("login_failed", 0, c)
		fail(c, 401, "Invalid email or password")
		return
	}
	token := randomToken()
	now := time.Now()
	session := Session{ID: digest(token), UserID: u.ID, AuthVersion: u.AuthVersion, CreatedAt: now, LastSeen: now, ExpiresAt: now.Add(7 * 24 * time.Hour)}
	e = a.db.Transaction(func(tx *gorm.DB) error {
		if old, e := c.Cookie(a.cookieName()); e == nil {
			if e = tx.Where("id = ?", digest(old)).Delete(&Session{}).Error; e != nil {
				return e
			}
		}
		return tx.Create(&session).Error
	})
	if e != nil {
		fail(c, 503, "Sign in temporarily unavailable")
		return
	}
	a.cookie(c, token, 7*24*3600)
	a.audit("login_succeeded", u.ID, c)
	if old, err := c.Cookie(a.cookieName()); err == nil {
		a.identities.Delete(digest(old))
	}
	response(c, 200, gin.H{"user": a.publicUser(c, u)})
}
func (a *App) authenticated() gin.HandlerFunc {
	return func(c *gin.Context) {
		token, e := c.Cookie(a.cookieName())
		if e != nil || len(token) != 43 {
			fail(c, 401, "Sign in required")
			c.Abort()
			return
		}
		var s Session
		now := time.Now()
		if e = a.db.Where("id = ? AND expires_at > ? AND last_seen > ?", digest(token), now, now.Add(-24*time.Hour)).First(&s).Error; e != nil {
			fail(c, 401, "Sign in required")
			c.Abort()
			return
		}
		var u User
		if a.db.First(&u, s.UserID).Error != nil || !u.Verified || u.Disabled || u.AuthVersion != s.AuthVersion {
			fail(c, 401, "Sign in required")
			c.Abort()
			return
		}
		if strings.HasPrefix(u.Email, "yuanyu:") && !a.validateYuanyu(c, s.ID, u) {
			fail(c, 401, "Sign in required")
			c.Abort()
			return
		}
		if now.Sub(s.LastSeen) > time.Minute {
			if a.db.Model(&Session{}).Where("id = ?", s.ID).Update("last_seen", now).Error != nil {
				fail(c, 503, "Session unavailable")
				c.Abort()
				return
			}
		}
		c.Set("user", u)
		c.Set("session", s.ID)
		c.Next()
	}
}
func currentUser(c *gin.Context) User { return c.MustGet("user").(User) }
func (a *App) me(c *gin.Context) {
	u := currentUser(c)
	var n int64
	if a.db.Model(&Project{}).Where("user_id = ?", u.ID).Count(&n).Error != nil {
		fail(c, 503, "Storage unavailable")
		return
	}
	response(c, 200, gin.H{"user": a.publicUser(c, u), "limits": a.limits(), "usedBytes": u.UsedBytes, "projectCount": n})
}

func (a *App) publicUser(c *gin.Context, u User) gin.H {
	if profile, ok := c.Get("yuanyu_user"); ok {
		p := profile.(yuanyuUser)
		if strings.HasPrefix(u.Email, "yuanyu:") {
			return gin.H{"id": u.ID, "email": p.Email, "username": p.Username, "displayName": p.DisplayName, "provider": "yuanyu", "yuanyuLinked": false, "admin": false}
		}
		return gin.H{"id": u.ID, "email": u.Email, "username": u.Email, "displayName": u.Email, "provider": "local", "yuanyuLinked": true, "yuanyuUsername": p.Username, "admin": u.Admin}
	}
	var linked YuanyuAccount
	linkedAccount := a.db.Where("user_id = ?", u.ID).First(&linked).Error == nil
	username, email := u.Email, u.Email
	if u.LoginName != nil {
		username, email = *u.LoginName, ""
	}
	return gin.H{"id": u.ID, "email": email, "username": username, "displayName": username, "provider": "local", "yuanyuLinked": linkedAccount, "yuanyuUsername": linked.Username, "admin": u.Admin}
}
func (a *App) logout(c *gin.Context) {
	if a.db.Where("id = ?", c.MustGet("session")).Delete(&Session{}).Error != nil {
		fail(c, 503, "Sign out unavailable")
		return
	}
	if value, found := a.identities.LoadAndDelete(c.MustGet("session")); found {
		identity := value.(*yuanyuIdentity)
		identity.mu.Lock()
		_, err := identity.request(c.Request.Context(), http.MethodPost, "/api/user/auth/logout", gin.H{})
		identity.mu.Unlock()
		if err != nil {
			a.audit("yuanyu_logout_unavailable", currentUser(c).ID, c)
		}
	}
	a.cookie(c, "", -1)
	a.audit("logout", currentUser(c).ID, c)
	response(c, 200, gin.H{"message": "Signed out"})
}
