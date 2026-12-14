package account

import (
	"bufio"
	"crypto/rand"
	"crypto/subtle"
	"crypto/tls"
	"encoding/base64"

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

	"yuanyu-studio/backend/internal/common"
	"yuanyu-studio/backend/internal/database"
	"yuanyu-studio/backend/internal/httpx"
	"yuanyu-studio/backend/internal/projects"
)

func HashPassword(password string) string {
	salt := make([]byte, 16)
	if _, e := rand.Read(salt); e != nil {
		panic(e)
	}
	h := argon2.IDKey([]byte(password), salt, 2, 19*1024, 1, 32)
	return "$argon2id$v=19$m=19456,t=2,p=1$" + base64.RawStdEncoding.EncodeToString(salt) + "$" + base64.RawStdEncoding.EncodeToString(h)
}
func PasswordMatches(encoded, password string) bool {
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

var dummyPassword = HashPassword("unavailable-account-dummy-password")

var passwordBlocklist = map[string]bool{}

// LoadPasswordBlocklist 加载部署者指定的补充弱口令表。
func LoadPasswordBlocklist(filename string) error {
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

// PasswordValid 检查本地账号密码是否符合强度要求。
func PasswordValid(p string) bool {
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
type MailMessage struct{ Email, Subject, Text string }

func (a *Service) sendMail(m MailMessage) error {
	settings, err := a.MailSettings()
	if err != nil {
		return err
	}
	return deliverMail(settings, m)
}

func deliverMail(settings mailSettings, m MailMessage) error {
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
func (a *Service) issueChallenge(tx *gorm.DB, u database.User, kind string, pendingPassword string) (MailMessage, error) {
	token := common.RandomToken()
	if e := tx.Where("user_id = ? AND kind = ?", u.ID, kind).Delete(&database.Challenge{}).Error; e != nil {
		return MailMessage{}, e
	}
	ch := database.Challenge{ID: common.Digest(token), UserID: u.ID, Kind: kind, PendingPassword: pendingPassword, ExpiresAt: time.Now().Add(30 * time.Minute)}
	if e := tx.Create(&ch).Error; e != nil {
		return MailMessage{}, e
	}
	return MailMessage{Email: u.Email, Subject: "Yuanyu Studio account verification", Text: "Open Yuanyu Studio to continue:\n" + a.cfg.Origin + "/account#action=" + kind + "&token=" + url.QueryEscape(token) + "\nThis link expires in 30 minutes. If you did not request it, ignore this email."}, nil
}
func (a *Service) AuthLimited(c *gin.Context, email string) bool {
	if a.rate.Limited("auth-ip:"+c.ClientIP(), 30, 15*time.Minute) || a.rate.Limited("auth-account:"+common.Digest(email), 10, 15*time.Minute) {
		httpx.Fail(c, 429, "Too many attempts; try again later")
		return true
	}
	return false
}
func (a *Service) queueMail(c *gin.Context, m MailMessage) bool {
	select {
	case a.mail <- m:
		return true
	default:
		httpx.Fail(c, 503, "Email temporarily unavailable")
		return false
	}
}
func (a *Service) Register(c *gin.Context) {
	var in credentials
	if !httpx.DecodeJSON(c, &in) {
		return
	}
	email, valid := emailAddress(in.Email)
	if !valid || !PasswordValid(in.Password) {
		httpx.Fail(c, 400, "Use a valid email and a password of 8 to 128 characters with letters, numbers, and symbols")
		return
	}
	if a.AuthLimited(c, email) {
		return
	}
	settings, mailErr := a.MailSettings()
	if mailErr != nil || settings.Host == "" || settings.From == "" {
		httpx.Fail(c, 503, "Email service not configured")
		return
	}
	hash := HashPassword(in.Password)
	var message MailMessage
	e := a.db.Transaction(func(tx *gorm.DB) error {
		var u database.User
		e := database.LockForUpdate(tx).Where("email = ?", email).First(&u).Error
		if errors.Is(e, gorm.ErrRecordNotFound) {
			u = database.User{Email: email, Password: dummyPassword}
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
		httpx.Fail(c, 503, "Registration temporarily unavailable")
		return
	}
	if message.Email != "" && !a.queueMail(c, message) {
		return
	}
	Audit("registration_requested", 0, c)
	httpx.JSON(c, 202, gin.H{"message": "If eligible, a verification email has been sent"})
}
func (a *Service) Verify(c *gin.Context) { a.consumeChallenge(c, "verify") }
func (a *Service) Reset(c *gin.Context)  { a.consumeChallenge(c, "reset") }
func (a *Service) consumeChallenge(c *gin.Context, kind string) {
	var in credentials
	if !httpx.DecodeJSON(c, &in) {
		return
	}
	if len(in.Token) != 43 || (kind == "reset" && !PasswordValid(in.Password)) {
		httpx.Fail(c, 400, "Invalid or expired link")
		return
	}
	if a.AuthLimited(c, common.Digest(in.Token)) {
		return
	}
	hash := ""
	if kind == "reset" {
		hash = HashPassword(in.Password)
	}
	var userID uint
	e := a.db.Transaction(func(tx *gorm.DB) error {
		var initial database.Challenge
		if e := tx.Where("id = ? AND kind = ?", common.Digest(in.Token), kind).First(&initial).Error; e != nil {
			return e
		}
		var owner database.User
		if e := database.LockForUpdate(tx).First(&owner, initial.UserID).Error; e != nil {
			return e
		}
		var ch database.Challenge
		if e := database.LockForUpdate(tx).Where("id = ? AND kind = ? AND expires_at > ?", common.Digest(in.Token), kind, time.Now()).First(&ch).Error; e != nil {
			return e
		}
		result := tx.Where("id = ? AND kind = ?", ch.ID, kind).Delete(&database.Challenge{})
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
		if e := tx.Model(&database.User{}).Where("id = ?", ch.UserID).Updates(map[string]any{"password": hash, "auth_version": gorm.Expr("auth_version + ?", 1)}).Error; e != nil {
			return e
		}
		return tx.Where("user_id = ?", ch.UserID).Delete(&database.Session{}).Error
	})
	if e != nil {
		httpx.Fail(c, 400, "Invalid or expired link")
		return
	}
	Audit(kind+"_completed", userID, c)
	httpx.JSON(c, 200, gin.H{"message": "Account updated; please sign in"})
}
func (a *Service) Forgot(c *gin.Context) {
	var in credentials
	if !httpx.DecodeJSON(c, &in) {
		return
	}
	email, valid := emailAddress(in.Email)
	if !valid {
		httpx.Fail(c, 400, "Invalid email")
		return
	}
	if a.AuthLimited(c, email) {
		return
	}
	settings, mailErr := a.MailSettings()
	if mailErr != nil || settings.Host == "" || settings.From == "" {
		httpx.Fail(c, 503, "Email service not configured")
		return
	}
	var message MailMessage
	e := a.db.Transaction(func(tx *gorm.DB) error {
		var u database.User
		if e := database.LockForUpdate(tx).Where("email = ? AND verified = ?", email, true).First(&u).Error; e != nil {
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
		httpx.Fail(c, 503, "Email temporarily unavailable")
		return
	}
	if message.Email != "" && !a.queueMail(c, message) {
		return
	}
	Audit("password_reset_requested", 0, c)
	httpx.JSON(c, 202, gin.H{"message": "If eligible, a recovery email has been sent"})
}
func (a *Service) CookieName() string {
	if a.cfg.Development {
		return "yuanyu_session"
	}
	return "__Host-yuanyu_session"
}
func (a *Service) cookie(c *gin.Context, value string, maxAge int) {
	http.SetCookie(c.Writer, &http.Cookie{Name: a.CookieName(), Value: value, Path: "/", MaxAge: maxAge, HttpOnly: true, Secure: !a.cfg.Development, SameSite: http.SameSiteStrictMode})
}
func (a *Service) Login(c *gin.Context) {
	var in credentials
	if !httpx.DecodeJSON(c, &in) {
		return
	}
	account := strings.ToLower(strings.TrimSpace(in.Email))
	if a.AuthLimited(c, account) {
		return
	}
	if len(in.Password) > 512 {
		httpx.Fail(c, 401, "Invalid email or password")
		return
	}
	var u database.User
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
	match := PasswordMatches(hash, in.Password)
	if e != nil || !match || !u.Verified || u.Disabled {
		Audit("login_failed", 0, c)
		httpx.Fail(c, 401, "Invalid email or password")
		return
	}
	token := common.RandomToken()
	now := time.Now()
	session := database.Session{ID: common.Digest(token), UserID: u.ID, AuthVersion: u.AuthVersion, CreatedAt: now, LastSeen: now, ExpiresAt: now.Add(7 * 24 * time.Hour)}
	e = a.db.Transaction(func(tx *gorm.DB) error {
		if old, e := c.Cookie(a.CookieName()); e == nil {
			if e = tx.Where("id = ?", common.Digest(old)).Delete(&database.Session{}).Error; e != nil {
				return e
			}
		}
		return tx.Create(&session).Error
	})
	if e != nil {
		httpx.Fail(c, 503, "Sign in temporarily unavailable")
		return
	}
	a.cookie(c, token, 7*24*3600)
	Audit("login_succeeded", u.ID, c)
	if old, err := c.Cookie(a.CookieName()); err == nil {
		a.identities.Delete(common.Digest(old))
	}
	httpx.JSON(c, 200, gin.H{"user": a.publicUser(c, u)})
}
func (a *Service) Authenticated() gin.HandlerFunc {
	return func(c *gin.Context) {
		token, e := c.Cookie(a.CookieName())
		if e != nil || len(token) != 43 {
			httpx.Fail(c, 401, "Sign in required")
			c.Abort()
			return
		}
		var s database.Session
		now := time.Now()
		if e = a.db.Where("id = ? AND expires_at > ? AND last_seen > ?", common.Digest(token), now, now.Add(-24*time.Hour)).First(&s).Error; e != nil {
			httpx.Fail(c, 401, "Sign in required")
			c.Abort()
			return
		}
		var u database.User
		if a.db.First(&u, s.UserID).Error != nil || !u.Verified || u.Disabled || u.AuthVersion != s.AuthVersion {
			httpx.Fail(c, 401, "Sign in required")
			c.Abort()
			return
		}
		if strings.HasPrefix(u.Email, "yuanyu:") && !a.validateYuanyu(c, s.ID, u) {
			httpx.Fail(c, 401, "Sign in required")
			c.Abort()
			return
		}
		if now.Sub(s.LastSeen) > time.Minute {
			if a.db.Model(&database.Session{}).Where("id = ?", s.ID).Update("last_seen", now).Error != nil {
				httpx.Fail(c, 503, "Session unavailable")
				c.Abort()
				return
			}
		}
		c.Set("user", u)
		c.Set("session", s.ID)
		c.Next()
	}
}
func (a *Service) Me(c *gin.Context) {
	u := httpx.User(c)
	var n int64
	if a.db.Model(&database.Project{}).Where("user_id = ?", u.ID).Count(&n).Error != nil {
		httpx.Fail(c, 503, "Storage unavailable")
		return
	}
	httpx.JSON(c, 200, gin.H{"user": a.publicUser(c, u), "limits": projects.Limits(a.cfg), "usedBytes": u.UsedBytes, "projectCount": n})
}

func (a *Service) publicUser(c *gin.Context, u database.User) gin.H {
	if profile, ok := c.Get("yuanyu_user"); ok {
		p := profile.(yuanyuUser)
		if strings.HasPrefix(u.Email, "yuanyu:") {
			return gin.H{"id": u.ID, "email": p.Email, "username": p.Username, "displayName": p.DisplayName, "provider": "yuanyu", "yuanyuLinked": false, "admin": false}
		}
		return gin.H{"id": u.ID, "email": u.Email, "username": u.Email, "displayName": u.Email, "provider": "local", "yuanyuLinked": true, "yuanyuUsername": p.Username, "admin": u.Admin}
	}
	var linked database.YuanyuAccount
	linkedAccount := a.db.Where("user_id = ?", u.ID).First(&linked).Error == nil
	username, email := u.Email, u.Email
	if u.LoginName != nil {
		username, email = *u.LoginName, ""
	}
	return gin.H{"id": u.ID, "email": email, "username": username, "displayName": username, "provider": "local", "yuanyuLinked": linkedAccount, "yuanyuUsername": linked.Username, "admin": u.Admin}
}
func (a *Service) Logout(c *gin.Context) {
	if a.db.Where("id = ?", c.MustGet("session")).Delete(&database.Session{}).Error != nil {
		httpx.Fail(c, 503, "Sign out unavailable")
		return
	}
	if value, found := a.identities.LoadAndDelete(c.MustGet("session")); found {
		identity := value.(*yuanyuIdentity)
		identity.mu.Lock()
		_, err := identity.request(c.Request.Context(), http.MethodPost, "/api/user/auth/logout", gin.H{})
		identity.mu.Unlock()
		if err != nil {
			Audit("yuanyu_logout_unavailable", httpx.User(c).ID, c)
		}
	}
	a.cookie(c, "", -1)
	Audit("logout", httpx.User(c).ID, c)
	httpx.JSON(c, 200, gin.H{"message": "Signed out"})
}
