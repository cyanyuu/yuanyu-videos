package account

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"net"
	"net/mail"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"yuanyu-studio/backend/internal/common"
	"yuanyu-studio/backend/internal/httpx"
)

type mailSettings struct {
	Host     string `json:"host"`
	Port     string `json:"port"`
	Security string `json:"security"`
	Username string `json:"username"`
	Password string `json:"password"`
	From     string `json:"from"`
}

// Mail credentials use the server master key with a separate authenticated purpose.
func (a *Service) mailSettingsCipher() (cipher.AEAD, error) {
	if len(a.cfg.APIKeyEncryptionKey) != 32 {
		return nil, errors.New("server key encryption is not configured")
	}
	block, err := aes.NewCipher(a.cfg.APIKeyEncryptionKey)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

func (a *Service) MailSettings() (mailSettings, error) {
	a.mailMu.Lock()
	defer a.mailMu.Unlock()
	var encrypted string
	err := common.ReadPrivateJSON(filepath.Join(a.cfg.DataDir, "mail-settings.json"), &encrypted)
	if errors.Is(err, os.ErrNotExist) {
		security := a.cfg.SMTPSecurity
		if security == "" {
			security = "starttls"
		}
		port := a.cfg.SMTPPort
		if port == "" {
			port = "587"
		}
		return mailSettings{Host: a.cfg.SMTPHost, Port: port, Security: security, Username: a.cfg.SMTPUser, Password: a.cfg.SMTPPassword, From: a.cfg.SMTPFrom}, nil
	}
	if err != nil {
		return mailSettings{}, err
	}
	sealed, err := base64.RawStdEncoding.DecodeString(encrypted)
	if err != nil {
		return mailSettings{}, err
	}
	gcm, err := a.mailSettingsCipher()
	if err != nil {
		return mailSettings{}, err
	}
	if len(sealed) < gcm.NonceSize()+gcm.Overhead() {
		return mailSettings{}, errors.New("invalid encrypted mail settings")
	}
	data, err := gcm.Open(nil, sealed[:gcm.NonceSize()], sealed[gcm.NonceSize():], []byte("yuanyu-studio:mail-settings:v1"))
	if err != nil {
		return mailSettings{}, err
	}
	var settings mailSettings
	err = common.Unmarshal(data, &settings)
	return settings, err
}

// Only configuration state crosses the API boundary; credentials are never returned.
func mailSettingsView(settings mailSettings) gin.H {
	return gin.H{"host": settings.Host, "port": settings.Port, "security": settings.Security, "username": settings.Username, "from": settings.From, "passwordConfigured": settings.Password != ""}
}

func (a *Service) GetMailSettings(c *gin.Context) {
	settings, err := a.MailSettings()
	if err != nil {
		httpx.Fail(c, 503, "Mail settings unavailable")
		return
	}
	httpx.JSON(c, 200, mailSettingsView(settings))
}

// Used for both saving and testing, so neither path bypasses reauthentication or validation.
func (a *Service) requestedMailSettings(c *gin.Context) (mailSettings, string, bool) {
	var input struct {
		mailSettings
		CurrentPassword string `json:"currentPassword"`
		Recipient       string `json:"recipient"`
	}
	if !httpx.DecodeJSON(c, &input) {
		return mailSettings{}, "", false
	}
	u := httpx.User(c)
	if a.AuthLimited(c, "admin:"+strconv.FormatUint(uint64(u.ID), 10)) {
		return mailSettings{}, "", false
	}
	if len(input.CurrentPassword) > 512 || !PasswordMatches(u.Password, input.CurrentPassword) {
		Audit("mail_settings_reauthentication_failed", u.ID, c)
		httpx.Fail(c, 403, "Current administrator password is incorrect")
		return mailSettings{}, "", false
	}
	settings := input.mailSettings
	settings.Host = strings.ToLower(strings.TrimSpace(settings.Host))
	settings.Port = strings.TrimSpace(settings.Port)
	settings.Username = strings.TrimSpace(settings.Username)
	settings.From = strings.TrimSpace(settings.From)
	port, err := strconv.Atoi(settings.Port)
	from, fromErr := mail.ParseAddress(settings.From)
	if settings.Host == "" || strings.ContainsAny(settings.Host, " \t\r\n/\\@?#") || (strings.Contains(settings.Host, ":") && net.ParseIP(settings.Host) == nil) || err != nil || port < 1 || port > 65535 || fromErr != nil || strings.ContainsAny(settings.From, "\r\n") || strings.ContainsAny(settings.Username, "\r\n") {
		httpx.Fail(c, 400, "Invalid SMTP host, port, username, or sender address")
		return mailSettings{}, "", false
	}
	if settings.Security != "tls" && settings.Security != "starttls" {
		httpx.Fail(c, 400, "Choose SSL/TLS or STARTTLS")
		return mailSettings{}, "", false
	}
	settings.From = from.String()
	if settings.Password == "" {
		previous, err := a.MailSettings()
		if err != nil {
			httpx.Fail(c, 503, "Mail settings unavailable")
			return mailSettings{}, "", false
		}
		// Do not forward an existing credential to a newly selected SMTP server/account.
		if previous.Password != "" && (settings.Host != strings.ToLower(previous.Host) || settings.Username != previous.Username) {
			httpx.Fail(c, 400, "Enter a new SMTP password when changing the host or username")
			return mailSettings{}, "", false
		}
		settings.Password = previous.Password
	}
	if (settings.Username == "") != (settings.Password == "") {
		httpx.Fail(c, 400, "SMTP username and password must be configured together")
		return mailSettings{}, "", false
	}
	return settings, input.Recipient, true
}

func (a *Service) SaveMailSettings(c *gin.Context) {
	settings, _, ok := a.requestedMailSettings(c)
	if !ok {
		return
	}
	data, err := common.Marshal(settings)
	if err != nil {
		httpx.Fail(c, 503, "Mail settings unavailable")
		return
	}
	gcm, err := a.mailSettingsCipher()
	if err != nil {
		httpx.Fail(c, 503, "Mail settings unavailable")
		return
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err = rand.Read(nonce); err != nil {
		httpx.Fail(c, 503, "Mail settings unavailable")
		return
	}
	sealed := gcm.Seal(nonce, nonce, data, []byte("yuanyu-studio:mail-settings:v1"))
	a.mailMu.Lock()
	err = common.WritePrivateJSON(filepath.Join(a.cfg.DataDir, "mail-settings.json"), base64.RawStdEncoding.EncodeToString(sealed))
	a.mailMu.Unlock()
	if err != nil {
		httpx.Fail(c, 503, "Mail settings unavailable")
		return
	}
	Audit("mail_settings_updated", httpx.User(c).ID, c)
	httpx.JSON(c, 200, mailSettingsView(settings))
}

func (a *Service) TestMailSettings(c *gin.Context) {
	settings, recipient, ok := a.requestedMailSettings(c)
	if !ok {
		return
	}
	recipient, valid := emailAddress(recipient)
	if !valid {
		httpx.Fail(c, 400, "Enter a valid test email address")
		return
	}
	// A test sends only this fixed message, never verification or recovery tokens.
	err := deliverMail(settings, MailMessage{Email: recipient, Subject: "Yuanyu Studio SMTP test", Text: "Your Yuanyu Studio email settings are working. This is a test email."})
	if err != nil {
		Audit("mail_test_failed", httpx.User(c).ID, c)
		httpx.Fail(c, 502, "Test email failed; check the SMTP host, port, encryption, credentials, and sender permissions")
		return
	}
	Audit("mail_test_sent", httpx.User(c).ID, c)
	httpx.JSON(c, 200, gin.H{"message": "Test email accepted by the SMTP server"})
}
