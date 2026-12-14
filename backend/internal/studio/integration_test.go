package studio

import (
	"archive/zip"
	"bytes"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"yuanyu-studio/backend/internal/account"
	"yuanyu-studio/backend/internal/common"
	"yuanyu-studio/backend/internal/config"
	"yuanyu-studio/backend/internal/database"
)

type testCredentials struct{ Email, Password, Token string }

var testUserIDs = map[string]string{}

func fixture(t *testing.T) (*App, *http.Client, chan account.MailMessage) {
	t.Helper()
	dir := t.TempDir()
	for _, sub := range []string{"archives", "staging"} {
		require.NoError(t, os.Mkdir(filepath.Join(dir, sub), 0700))
	}
	cfg := config.Config{Origin: "http://localhost:3000", Development: true, Driver: "sqlite", DSN: filepath.Join(dir, "test.db"), DataDir: dir, Projects: 1, UserBytes: 4 << 20, TotalBytes: 8 << 20, ImageBytes: 1 << 20, VideoBytes: 2 << 20, MinFree: 1, SMTPHost: "capture", SMTPFrom: "test@example.com", APIKeyEncryptionKey: []byte("0123456789abcdef0123456789abcdef")}
	if driver := os.Getenv("DATABASE_TEST_DRIVER"); driver != "" {
		cfg.Driver = driver
		cfg.DSN = os.Getenv("DATABASE_TEST_DSN")
		require.NotEmpty(t, cfg.DSN)
		cfg.TablePrefix = "test_" + common.Digest(common.RandomToken())[:12] + "_"
	}
	db, e := database.Open(cfg)
	require.NoError(t, e)
	sqlDB, e := db.DB()
	require.NoError(t, e)
	t.Cleanup(func() {
		if cfg.TablePrefix != "" {
			_ = db.Migrator().DropTable(&database.Session{}, &database.Challenge{}, &database.Project{}, &database.YuanyuAccount{}, &database.EncryptedAPIKeys{}, &database.SystemSetup{}, &database.User{}, &database.StorageQuota{}, &database.ConfigurationError{})
		}
		sqlDB.Close()
	})
	client := &http.Client{Transport: &yuanyuAuthTransport{t: t, users: map[string]uint{}, tokens: map[string]uint{}}}
	mail := make(chan account.MailMessage, 64)
	app := newApp(&cfg, db, client, mail)
	if err := db.Model(&database.SystemSetup{}).Where("id = ?", 1).Update("initialized", true).Error; err != nil {
		t.Fatal(err)
	}
	return app, client, mail
}
func request(t *testing.T, h http.Handler, method, path string, payload any, cookie *http.Cookie) *httptest.ResponseRecorder {
	t.Helper()
	var data io.Reader
	if payload != nil {
		b, e := common.Marshal(payload)
		require.NoError(t, e)
		data = bytes.NewReader(b)
	}
	req := httptest.NewRequest(method, path, data)
	req.Header.Set("Origin", "http://localhost:3000")
	req.Header.Set("X-Requested-With", "YuanyuStudio")
	req.Header.Set("Content-Type", "application/json")
	if cookie != nil {
		req.AddCookie(cookie)
		req.Header.Set("X-Studio-User", testUserIDs[cookie.Value])
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	return w
}
func loginAs(t *testing.T, a *App, h http.Handler, username string) *http.Cookie {
	t.Helper()
	w := request(t, h, "POST", "/api/auth/login", map[string]string{"username": username, "password": "a reliable private passphrase!42"}, nil)
	require.Equal(t, 200, w.Code, w.Body.String())
	var data struct{ User struct{ ID uint } }
	require.NoError(t, common.Unmarshal(w.Body.Bytes(), &data))
	for _, cookie := range w.Result().Cookies() {
		if cookie.Name == a.accounts.CookieName() {
			testUserIDs[cookie.Value] = strconv.FormatUint(uint64(data.User.ID), 10)
			return cookie
		}
	}
	t.Fatal("login session cookie missing")
	return nil
}

// Implements only the upstream authentication contract. No real credentials or upstream account is used.
type yuanyuAuthTransport struct {
	t           *testing.T
	users       map[string]uint
	tokens      map[string]uint
	verified    bool
	expireLogin bool
}

func (r *yuanyuAuthTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	assert.Equal(r.t, "yuanyuapi.cyanyuu.com", req.URL.Host)
	assert.Equal(r.t, account.YuanyuOrigin, req.Header.Get("Origin"))
	var input map[string]string
	if req.Body != nil {
		require.NoError(r.t, common.DecodeJson(req.Body, &input))
	}
	payload := map[string]any{"success": false}
	status := 200
	username := ""
	switch req.URL.Path {
	case "/api/user/login":
		if input["password"] == "a reliable private passphrase!42" {
			username = input["username"]
			if username == "mfa" {
				username = ""
				expiresAt := time.Now().Add(5 * time.Minute)
				if r.expireLogin {
					expiresAt = time.Now().Add(-time.Second)
				}
				payload = map[string]any{"success": true, "data": map[string]any{"require_verification": true, "flow_token": "upstream-flow", "expires_at": expiresAt.Unix(), "methods": []map[string]any{{"method": "2fa", "available": true}}}}
			}
		}
	case "/api/user/login/verify":
		if input["flow_token"] == "upstream-flow" && input["method"] == "2fa" && input["code"] == "123456" && !r.verified {
			r.verified = true
			username = "mfa"
		}
	case "/api/user/self":
		id := r.tokens[strings.TrimPrefix(req.Header.Get("Authorization"), "Bearer ")]
		if id != 0 {
			payload = map[string]any{"success": true, "data": map[string]any{"id": id, "username": "writer", "email": "writer@example.com", "status": 1}}
		} else {
			status = 401
		}
	case "/api/user/auth/logout":
		delete(r.tokens, strings.TrimPrefix(req.Header.Get("Authorization"), "Bearer "))
		payload = map[string]any{"success": true}
	}
	if username != "" {
		if r.users[username] == 0 {
			r.users[username] = uint(len(r.users) + 1)
		}
		id := r.users[username]
		access := "access-" + username
		r.tokens[access] = id
		payload = map[string]any{"success": true, "data": map[string]any{"access_token": access, "user": map[string]any{"id": id, "username": username, "status": 1}}}
	}
	data, err := common.Marshal(payload)
	require.NoError(r.t, err)
	return &http.Response{StatusCode: status, Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(bytes.NewReader(data))}, nil
}

func archiveBytes(t *testing.T, name string) []byte {
	t.Helper()
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	w, e := z.Create(name)
	require.NoError(t, e)
	_, e = w.Write([]byte(`{"app":"infinite-canvas","version":4,"entries":[{"kind":"canvas","document":{"id":"local-project","nodes":[],"connections":[]}}],"files":[]}`))
	require.NoError(t, e)
	require.NoError(t, z.Close())
	return b.Bytes()
}
func uploadProject(t *testing.T, h http.Handler, id, revision string, cookie *http.Cookie, data []byte) *httptest.ResponseRecorder {
	t.Helper()
	var b bytes.Buffer
	m := multipart.NewWriter(&b)
	require.NoError(t, m.WriteField("name", "My canvas"))
	require.NoError(t, m.WriteField("revision", revision))
	p, e := m.CreateFormFile("archive", "project.zip")
	require.NoError(t, e)
	_, e = p.Write(data)
	require.NoError(t, e)
	require.NoError(t, m.Close())
	req := httptest.NewRequest("PUT", "/api/cloud/projects/"+id, &b)
	req.Header.Set("Content-Type", m.FormDataContentType())
	req.Header.Set("Origin", "http://localhost:3000")
	req.Header.Set("X-Requested-With", "YuanyuStudio")
	req.AddCookie(cookie)
	req.Header.Set("X-Studio-User", testUserIDs[cookie.Value])
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	return w
}
func TestAuthenticationSecurity(t *testing.T) {
	t.Run("mail configuration protects credentials and applies to account email", func(t *testing.T) {
		a, _, mail := fixture(t)
		a.cfg.SMTPHost = ""
		h := a.router()
		admin := database.User{Email: "mail-admin@example.com", Password: account.HashPassword("A-private-password-42!"), Verified: true, Admin: true}
		ordinary := database.User{Email: "mail-user@example.com", Password: admin.Password, Verified: true}
		require.NoError(t, a.db.Create(&admin).Error)
		require.NoError(t, a.db.Create(&ordinary).Error)
		login := func(email string) *http.Cookie {
			w := request(t, h, "POST", "/api/auth/local/login", testCredentials{Email: email, Password: "A-private-password-42!"}, nil)
			require.Equal(t, 200, w.Code)
			require.NotEmpty(t, w.Result().Cookies())
			return w.Result().Cookies()[0]
		}
		adminCookie := login(admin.Email)
		ordinaryCookie := login(ordinary.Email)
		input := map[string]string{"host": "smtp.example.com", "port": "465", "security": "tls", "username": "sender@example.com", "password": "smtp-authorization-code", "from": "Studio <sender@example.com>", "currentPassword": "wrong"}
		assert.Equal(t, 401, request(t, h, "GET", "/api/admin/mail", nil, nil).Code)
		assert.Equal(t, 403, request(t, h, "GET", "/api/admin/mail", nil, ordinaryCookie).Code)
		assert.Equal(t, 403, request(t, h, "PUT", "/api/admin/mail", input, ordinaryCookie).Code)
		assert.Equal(t, 403, request(t, h, "POST", "/api/admin/mail/test", input, ordinaryCookie).Code)
		assert.Equal(t, 403, request(t, h, "PUT", "/api/admin/mail", input, adminCookie).Code)
		assert.Equal(t, 403, request(t, h, "POST", "/api/admin/mail/test", input, adminCookie).Code)
		input["currentPassword"] = "A-private-password-42!"
		w := request(t, h, "PUT", "/api/admin/mail", input, adminCookie)
		require.Equal(t, 200, w.Code, w.Body.String())
		assert.NotContains(t, w.Body.String(), input["password"])
		assert.Contains(t, w.Body.String(), `"passwordConfigured":true`)
		stored, err := os.ReadFile(filepath.Join(a.cfg.DataDir, "mail-settings.json"))
		require.NoError(t, err)
		assert.NotContains(t, string(stored), input["password"])
		assert.NotContains(t, string(stored), input["username"])
		restarted := newApp(a.cfg, a.db, nil, nil)
		settings, err := restarted.accounts.MailSettings()
		require.NoError(t, err)
		assert.Equal(t, input["password"], settings.Password)
		assert.Equal(t, "tls", settings.Security)
		input["password"] = ""
		assert.Equal(t, 200, request(t, h, "PUT", "/api/admin/mail", input, adminCookie).Code)
		settings, err = a.accounts.MailSettings()
		require.NoError(t, err)
		assert.Equal(t, "smtp-authorization-code", settings.Password)
		input["host"] = "other.example.com"
		assert.Equal(t, 400, request(t, h, "PUT", "/api/admin/mail", input, adminCookie).Code)
		assert.Equal(t, 400, request(t, h, "POST", "/api/admin/mail/test", input, adminCookie).Code)
		input["host"] = "smtp.example.com"
		input["security"] = "none"
		assert.Equal(t, 400, request(t, h, "PUT", "/api/admin/mail", input, adminCookie).Code)
		input["security"] = "tls"
		input["recipient"] = "not-an-email"
		assert.Equal(t, 400, request(t, h, "POST", "/api/admin/mail/test", input, adminCookie).Code)
		payload, err := common.Marshal(input)
		require.NoError(t, err)
		crossOrigin := httptest.NewRequest("PUT", "/api/admin/mail", bytes.NewReader(payload))
		crossOrigin.Header.Set("Origin", "https://other.example.com")
		crossOrigin.Header.Set("Content-Type", "application/json")
		crossOrigin.Header.Set("X-Requested-With", "YuanyuStudio")
		crossOrigin.AddCookie(adminCookie)
		w = httptest.NewRecorder()
		h.ServeHTTP(w, crossOrigin)
		assert.Equal(t, 403, w.Code)
		w = request(t, h, "POST", "/api/auth/local/register", testCredentials{Email: "new-mail-user@example.com", Password: "A-private-password-42!"}, nil)
		require.Equal(t, 202, w.Code, w.Body.String())
		assert.Len(t, mail, 1)
		w = request(t, h, "POST", "/api/auth/local/forgot", testCredentials{Email: ordinary.Email}, nil)
		require.Equal(t, 202, w.Code, w.Body.String())
		assert.Len(t, mail, 2)
		require.NoError(t, os.WriteFile(filepath.Join(a.cfg.DataDir, "mail-settings.json"), []byte(`"corrupted"`), 0600))
		assert.Equal(t, 503, request(t, h, "GET", "/api/admin/mail", nil, adminCookie).Code)
		assert.Equal(t, 503, request(t, h, "POST", "/api/auth/local/forgot", testCredentials{Email: ordinary.Email}, nil).Code)
		_, err = a.accounts.MailSettings()
		assert.Error(t, err)
	})
	t.Run("API keys are encrypted at rest and isolated by account", func(t *testing.T) {
		a, _, _ := fixture(t)
		h := a.router()
		first := database.User{Email: "keys-one@example.com", Password: account.HashPassword("A-reliable-secret-42!"), Verified: true}
		second := database.User{Email: "keys-two@example.com", Password: account.HashPassword("A-reliable-secret-42!"), Verified: true}
		require.NoError(t, a.db.Create(&first).Error)
		require.NoError(t, a.db.Create(&second).Error)
		login := func(email string) *http.Cookie {
			w := request(t, h, "POST", "/api/auth/local/login", testCredentials{Email: email, Password: "A-reliable-secret-42!"}, nil)
			require.Equal(t, 200, w.Code, w.Body.String())
			cookie := w.Result().Cookies()[0]
			var identity struct {
				User struct {
					ID uint `json:"id"`
				} `json:"user"`
			}
			require.NoError(t, common.Unmarshal(w.Body.Bytes(), &identity))
			testUserIDs[cookie.Value] = strconv.FormatUint(uint64(identity.User.ID), 10)
			return cookie
		}
		firstCookie := login(first.Email)
		secondCookie := login(second.Email)
		secret := "yuanyu-secret-key-should-not-appear-in-database"
		channels := []map[string]any{{"id": "yuanyu", "name": "源语 API", "baseUrl": "https://yuanyuapi.cyanyuu.com", "groups": []map[string]any{{"id": "one", "name": "image", "apiKey": secret, "models": []any{}}}}}
		w := request(t, h, "PUT", "/api/account/api-keys", map[string]any{"channels": channels}, firstCookie)
		require.Equal(t, 200, w.Code, w.Body.String())
		var stored database.EncryptedAPIKeys
		require.NoError(t, a.db.First(&stored, "user_id = ?", first.ID).Error)
		assert.NotContains(t, stored.Ciphertext, secret)
		assert.Contains(t, stored.Ciphertext, "v1:")
		w = request(t, h, "GET", "/api/account/api-keys", nil, firstCookie)
		require.Equal(t, 200, w.Code, w.Body.String())
		assert.Contains(t, w.Body.String(), secret)
		w = request(t, h, "GET", "/api/account/api-keys", nil, secondCookie)
		require.Equal(t, 200, w.Code, w.Body.String())
		assert.NotContains(t, w.Body.String(), secret)
		previousKey := a.cfg.APIKeyEncryptionKey
		a.cfg.APIKeyEncryptionKey = nil
		assert.Equal(t, 503, request(t, h, "PUT", "/api/account/api-keys", map[string]any{"channels": channels}, firstCookie).Code)
		a.cfg.APIKeyEncryptionKey = previousKey
		require.NoError(t, a.db.Create(&database.EncryptedAPIKeys{UserID: second.ID, Ciphertext: stored.Ciphertext}).Error)
		assert.Equal(t, 503, request(t, h, "GET", "/api/account/api-keys", nil, secondCookie).Code)
	})
	t.Run("first run creates the administrator without email delivery", func(t *testing.T) {
		a, _, _ := fixture(t)
		a.cfg.SMTPHost = ""
		assert.True(t, account.PasswordValid("Abcdef1!"))
		assert.False(t, account.PasswordValid("Abcdef1"))
		assert.False(t, account.PasswordValid("Abcdef12"))
		assert.False(t, account.PasswordValid("Ab1!"))
		require.NoError(t, a.db.Model(&database.SystemSetup{}).Where("id = ?", 1).Update("initialized", false).Error)
		ordinary := database.User{Email: "preexisting@example.com", Password: account.HashPassword("a reliable private passphrase!42"), Verified: false}
		require.NoError(t, a.db.Create(&ordinary).Error)
		h := a.router()
		assert.Contains(t, request(t, h, "GET", "/api/setup/status", nil, nil).Body.String(), `"initialized":false`)
		input := map[string]string{"username": "owner.admin", "password": "a reliable private passphrase!42", "confirmPassword": "different passphrase!42"}
		assert.Equal(t, 400, request(t, h, "POST", "/api/setup", input, nil).Code)
		input["confirmPassword"] = input["password"]
		body, err := common.Marshal(input)
		require.NoError(t, err)
		badOrigin := httptest.NewRequest("POST", "/api/setup", bytes.NewReader(body))
		badOrigin.Header.Set("Content-Type", "application/json")
		badOrigin.Header.Set("Origin", "https://attacker.example")
		badOrigin.Header.Set("X-Requested-With", "YuanyuStudio")
		badOriginResponse := httptest.NewRecorder()
		h.ServeHTTP(badOriginResponse, badOrigin)
		assert.Equal(t, 403, badOriginResponse.Code)
		w := request(t, h, "POST", "/api/setup", input, nil)
		require.Equal(t, 201, w.Code, w.Body.String())
		var admin database.User
		require.NoError(t, a.db.Where("login_name = ?", "owner.admin").First(&admin).Error)
		assert.True(t, admin.Admin)
		assert.True(t, admin.Verified)
		var cookie *http.Cookie
		for _, candidate := range w.Result().Cookies() {
			if candidate.Name == a.accounts.CookieName() {
				cookie = candidate
			}
		}
		require.NotNil(t, cookie)
		testUserIDs[cookie.Value] = strconv.FormatUint(uint64(admin.ID), 10)
		assert.Equal(t, 200, request(t, h, "GET", "/api/auth/me", nil, cookie).Code)
		w = request(t, h, "POST", "/api/auth/local/login", testCredentials{Email: "OWNER.ADMIN", Password: "a reliable private passphrase!42"}, nil)
		require.Equal(t, 200, w.Code, w.Body.String())
		assert.Equal(t, 409, request(t, h, "POST", "/api/setup", input, nil).Code)
		var total int64
		require.NoError(t, a.db.Model(&database.User{}).Count(&total).Error)
		assert.EqualValues(t, 2, total)
		assert.Contains(t, request(t, h, "GET", "/api/setup/status", nil, nil).Body.String(), `"initialized":true`)
	})
	t.Run("linking Yuanyu identity requires both accounts and reuses the Studio user", func(t *testing.T) {
		a, _, _ := fixture(t)
		h := a.router()
		local := database.User{Email: "linked@example.com", Password: account.HashPassword("a reliable private passphrase!42"), Verified: true}
		require.NoError(t, a.db.Create(&local).Error)
		w := request(t, h, "POST", "/api/auth/local/login", testCredentials{Email: local.Email, Password: "a reliable private passphrase!42"}, nil)
		require.Equal(t, 200, w.Code)
		var sessionCookie *http.Cookie
		for _, cookie := range w.Result().Cookies() {
			if cookie.Name == a.accounts.CookieName() {
				sessionCookie = cookie
			}
		}
		require.NotNil(t, sessionCookie)
		testUserIDs[sessionCookie.Value] = strconv.FormatUint(uint64(local.ID), 10)
		assert.Equal(t, 403, request(t, h, "POST", "/api/account/link/yuanyu", map[string]string{"currentPassword": "wrong", "username": "writer", "password": "a reliable private passphrase!42"}, sessionCookie).Code)
		w = request(t, h, "POST", "/api/account/link/yuanyu", map[string]string{"currentPassword": "a reliable private passphrase!42", "username": "writer", "password": "a reliable private passphrase!42"}, sessionCookie)
		require.Equal(t, 200, w.Code, w.Body.String())
		var rotated *http.Cookie
		for _, cookie := range w.Result().Cookies() {
			if cookie.Name == a.accounts.CookieName() {
				rotated = cookie
			}
		}
		require.NotNil(t, rotated)
		testUserIDs[rotated.Value] = strconv.FormatUint(uint64(local.ID), 10)
		assert.Equal(t, 401, request(t, h, "GET", "/api/auth/me", nil, sessionCookie).Code)
		var me struct {
			User struct {
				ID           uint `json:"id"`
				YuanyuLinked bool `json:"yuanyuLinked"`
			} `json:"user"`
		}
		require.Equal(t, 200, request(t, h, "GET", "/api/auth/me", nil, rotated).Code)
		w = request(t, h, "GET", "/api/auth/me", nil, rotated)
		require.NoError(t, common.Unmarshal(w.Body.Bytes(), &me))
		assert.Equal(t, local.ID, me.User.ID)
		assert.True(t, me.User.YuanyuLinked)
		upstream := loginAs(t, a, h, "writer")
		assert.Equal(t, strconv.FormatUint(uint64(local.ID), 10), testUserIDs[upstream.Value])
		other := database.User{Email: "other@example.com", Password: account.HashPassword("a reliable private passphrase!42"), Verified: true}
		require.NoError(t, a.db.Create(&other).Error)
		w = request(t, h, "POST", "/api/auth/local/login", testCredentials{Email: other.Email, Password: "a reliable private passphrase!42"}, nil)
		require.Equal(t, 200, w.Code)
		otherCookie := w.Result().Cookies()[0]
		testUserIDs[otherCookie.Value] = strconv.FormatUint(uint64(other.ID), 10)
		assert.Equal(t, 409, request(t, h, "POST", "/api/account/link/yuanyu", map[string]string{"currentPassword": "a reliable private passphrase!42", "username": "writer", "password": "a reliable private passphrase!42"}, otherCookie).Code)
	})
	t.Run("local registration and administrator authorization", func(t *testing.T) {
		a, _, mail := fixture(t)
		h := a.router()
		email := "admin@example.com"
		password := "a reliable private passphrase!42"
		w := request(t, h, "POST", "/api/auth/local/register", map[string]any{"email": email, "password": password, "admin": true}, nil)
		require.Equal(t, 202, w.Code, w.Body.String())
		message := <-mail
		_, fragment, ok := strings.Cut(message.Text, "&token=")
		require.True(t, ok)
		token, _, _ := strings.Cut(fragment, "\n")
		assert.Equal(t, 401, request(t, h, "POST", "/api/auth/local/login", testCredentials{Email: email, Password: password}, nil).Code)
		require.Equal(t, 200, request(t, h, "POST", "/api/auth/local/verify", testCredentials{Token: token}, nil).Code)
		assert.Equal(t, 400, request(t, h, "POST", "/api/auth/local/verify", testCredentials{Token: token}, nil).Code)
		w = request(t, h, "POST", "/api/auth/local/login", testCredentials{Email: email, Password: password}, nil)
		require.Equal(t, 200, w.Code, w.Body.String())
		cookie := w.Result().Cookies()[0]
		assert.Equal(t, 403, request(t, h, "GET", "/api/admin/users", nil, cookie).Code)
		var admin database.User
		require.NoError(t, a.db.Where("email = ?", email).First(&admin).Error)
		assert.False(t, admin.Admin)
		require.NoError(t, a.accounts.GrantAdmin(email))
		assert.Equal(t, 401, request(t, h, "GET", "/api/auth/me", nil, cookie).Code)
		w = request(t, h, "POST", "/api/auth/local/login", testCredentials{Email: email, Password: password}, nil)
		require.Equal(t, 200, w.Code, w.Body.String())
		cookie = w.Result().Cookies()[0]
		target := database.User{Email: "reader@example.com", Password: account.HashPassword(password), Verified: true}
		require.NoError(t, a.db.Create(&target).Error)
		w = request(t, h, "POST", "/api/auth/local/login", testCredentials{Email: target.Email, Password: password}, nil)
		require.Equal(t, 200, w.Code)
		targetCookie := w.Result().Cookies()[0]
		assert.Equal(t, 403, request(t, h, "GET", "/api/admin/users", nil, targetCookie).Code)
		w = request(t, h, "GET", "/api/admin/users", nil, cookie)
		require.Equal(t, 200, w.Code)
		assert.NotContains(t, w.Body.String(), target.Password)
		assert.Equal(t, 400, request(t, h, "POST", "/api/admin/users/"+strconv.FormatUint(uint64(admin.ID), 10), map[string]string{"action": "disable", "currentPassword": password}, cookie).Code)
		path := "/api/admin/users/" + strconv.FormatUint(uint64(target.ID), 10)
		assert.Equal(t, 403, request(t, h, "POST", path, map[string]string{"action": "disable", "currentPassword": "wrong"}, cookie).Code)
		assert.Equal(t, 200, request(t, h, "GET", "/api/auth/me", nil, targetCookie).Code)
		require.Equal(t, 200, request(t, h, "POST", path, map[string]string{"action": "disable", "currentPassword": password}, cookie).Code)
		assert.Equal(t, 401, request(t, h, "GET", "/api/auth/me", nil, targetCookie).Code)
		assert.Equal(t, 401, request(t, h, "POST", "/api/auth/local/login", testCredentials{Email: target.Email, Password: password}, nil).Code)
		require.Equal(t, 200, request(t, h, "POST", path, map[string]string{"action": "enable", "currentPassword": password}, cookie).Code)
		assert.Equal(t, 401, request(t, h, "GET", "/api/auth/me", nil, targetCookie).Code)
		w = request(t, h, "POST", "/api/auth/local/login", testCredentials{Email: target.Email, Password: password}, nil)
		require.Equal(t, 200, w.Code)
		targetCookie = w.Result().Cookies()[0]
		require.Equal(t, 200, request(t, h, "POST", path, map[string]string{"action": "revoke_sessions", "currentPassword": password}, cookie).Code)
		assert.Equal(t, 401, request(t, h, "GET", "/api/auth/me", nil, targetCookie).Code)
		upstreamCookie := loginAs(t, a, h, "upstream")
		upstreamID := testUserIDs[upstreamCookie.Value]
		require.Equal(t, 200, request(t, h, "POST", "/api/admin/users/"+upstreamID, map[string]string{"action": "disable", "currentPassword": password}, cookie).Code)
		assert.Equal(t, 401, request(t, h, "GET", "/api/auth/me", nil, upstreamCookie).Code)
		assert.Contains(t, request(t, h, "POST", "/api/auth/login", map[string]string{"username": "upstream", "password": password}, nil).Body.String(), "Sign in required")
		require.Equal(t, 202, request(t, h, "POST", "/api/auth/local/forgot", testCredentials{Email: email}, nil).Code)
		message = <-mail
		_, fragment, ok = strings.Cut(message.Text, "&token=")
		require.True(t, ok)
		token, _, _ = strings.Cut(fragment, "\n")
		require.Equal(t, 200, request(t, h, "POST", "/api/auth/local/reset", testCredentials{Token: token, Password: "Changed passphrase!42"}, nil).Code)
		assert.Equal(t, 401, request(t, h, "GET", "/api/auth/me", nil, cookie).Code)
		assert.Equal(t, 400, request(t, h, "POST", "/api/auth/local/reset", testCredentials{Token: token, Password: "Another passphrase!42"}, nil).Code)
	})
	a, client, _ := fixture(t)
	h := a.router()
	assert.Equal(t, 404, request(t, h, "POST", "/api/auth/register", map[string]string{}, nil).Code)
	assert.Equal(t, 401, request(t, h, "GET", "/api/relay/1/v1/models", nil, nil).Code)
	assert.Equal(t, 401, request(t, h, "POST", "/api/auth/login", map[string]string{"username": "writer", "password": "wrong"}, nil).Code)
	cookie := loginAs(t, a, h, "writer")
	assert.True(t, cookie.HttpOnly)
	assert.Equal(t, http.SameSiteStrictMode, cookie.SameSite)
	assert.Equal(t, 200, request(t, h, "GET", "/api/auth/me", nil, cookie).Code)
	req := httptest.NewRequest("POST", "/api/auth/logout", nil)
	req.Header.Set("Origin", "https://attacker.example")
	req.AddCookie(cookie)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	assert.Equal(t, 403, rec.Code)
	assert.Equal(t, 409, request(t, h, "GET", "/api/relay/999/v1/models", nil, cookie).Code)
	require.Equal(t, 200, request(t, h, "POST", "/api/auth/logout", nil, cookie).Code)
	assert.Equal(t, 401, request(t, h, "GET", "/api/auth/me", nil, cookie).Code)
	cookie = loginAs(t, a, h, "writer")
	transport := client.Transport.(*yuanyuAuthTransport)
	delete(transport.tokens, "access-writer")
	assert.Equal(t, 401, request(t, h, "GET", "/api/auth/me", nil, cookie).Code)
	cookie = loginAs(t, a, h, "writer")
	require.NoError(t, a.db.Model(&database.Session{}).Where("id = ?", common.Digest(cookie.Value)).Update("last_seen", time.Now().Add(-25*time.Hour)).Error)
	assert.Equal(t, 401, request(t, h, "GET", "/api/auth/me", nil, cookie).Code)
	transport.expireLogin = true
	w := request(t, h, "POST", "/api/auth/login", map[string]string{"username": "mfa", "password": "a reliable private passphrase!42"}, nil)
	require.Equal(t, 200, w.Code, w.Body.String())
	assert.Contains(t, w.Body.String(), "verificationRequired")
	pending := w.Result().Cookies()[0]
	assert.Equal(t, 401, request(t, h, "GET", "/api/auth/me", nil, pending).Code)
	assert.Equal(t, 401, request(t, h, "POST", "/api/auth/verify", map[string]string{"code": "123456"}, nil).Code)
	assert.Equal(t, 401, request(t, h, "POST", "/api/auth/verify", map[string]string{"code": "123456"}, pending).Code)
	transport.expireLogin = false
	w = request(t, h, "POST", "/api/auth/login", map[string]string{"username": "mfa", "password": "a reliable private passphrase!42"}, nil)
	require.Equal(t, 200, w.Code)
	pending = w.Result().Cookies()[0]
	w = request(t, h, "POST", "/api/auth/verify", map[string]string{"code": "123456"}, pending)
	require.Equal(t, 200, w.Code, w.Body.String())
	assert.Equal(t, 401, request(t, h, "POST", "/api/auth/verify", map[string]string{"code": "123456"}, pending).Code)
	var count int64
	require.NoError(t, a.db.Model(&database.User{}).Where("email = ?", "yuanyu:1").Count(&count).Error)
	assert.EqualValues(t, 1, count)
}
func TestCloudOwnershipQuotaAndRevision(t *testing.T) {
	a, _, _ := fixture(t)
	h := a.router()
	one := loginAs(t, a, h, "one@example.com")
	two := loginAs(t, a, h, "two@example.com")
	data := archiveBytes(t, "works.json")
	w := uploadProject(t, h, "project-one", "0", one, data)
	require.Equal(t, 200, w.Code, w.Body.String())
	var p database.Project
	require.NoError(t, common.Unmarshal(w.Body.Bytes(), &p))
	assert.EqualValues(t, 1, p.Revision)
	assert.Positive(t, p.Size)
	assert.Equal(t, 404, request(t, h, "GET", "/api/cloud/projects/project-one", nil, two).Code)
	staleRequest := httptest.NewRequest("GET", "/api/cloud/projects", nil)
	staleRequest.AddCookie(two)
	staleRequest.Header.Set("X-Studio-User", testUserIDs[one.Value])
	staleResponse := httptest.NewRecorder()
	h.ServeHTTP(staleResponse, staleRequest)
	assert.Equal(t, 409, staleResponse.Code)
	assert.Equal(t, 404, uploadProject(t, h, "project-one", "1", two, data).Code)
	assert.Equal(t, 409, uploadProject(t, h, "project-one", "0", one, data).Code)
	assert.Equal(t, 413, uploadProject(t, h, "project-two", "0", one, data).Code)
	assert.Equal(t, 400, uploadProject(t, h, "bad", "0", two, archiveBytes(t, "../works.json")).Code)
	w = uploadProject(t, h, "project-one", "1", one, data)
	require.Equal(t, 200, w.Code, w.Body.String())
	require.NoError(t, common.Unmarshal(w.Body.Bytes(), &p))
	assert.EqualValues(t, 2, p.Revision)
	for _, revision := range []string{"1", "2"} {
		req := httptest.NewRequest("DELETE", "/api/cloud/projects/project-one", nil)
		req.Header.Set("Origin", a.cfg.Origin)
		req.Header.Set("X-Requested-With", "YuanyuStudio")
		req.Header.Set("If-Match", revision)
		req.AddCookie(one)
		req.Header.Set("X-Studio-User", testUserIDs[one.Value])
		w = httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if revision == "1" {
			assert.Equal(t, 409, w.Code)
		} else {
			assert.Equal(t, 200, w.Code)
		}
	}
	var q database.StorageQuota
	require.NoError(t, a.db.First(&q, 1).Error)
	assert.Zero(t, q.UsedBytes)
	var user database.User
	require.NoError(t, a.db.Where("email = ?", "yuanyu:1").First(&user).Error)
	assert.Zero(t, user.UsedBytes)
	assert.Equal(t, 200, uploadProject(t, h, "project-two", "0", one, data).Code)
	a.cfg.UserBytes = 1
	assert.Equal(t, 413, uploadProject(t, h, "oversize", "0", two, data).Code)
	// A second migration must preserve existing projects and quota metadata.
	sqlDB, e := a.db.DB()
	require.NoError(t, e)
	require.NoError(t, sqlDB.Close())
	reopened, e := database.Open(*a.cfg)
	require.NoError(t, e)
	var count int64
	require.NoError(t, reopened.Model(&database.Project{}).Count(&count).Error)
	assert.EqualValues(t, 1, count)
	newSQL, e := reopened.DB()
	require.NoError(t, e)
	t.Cleanup(func() {
		if a.cfg.TablePrefix != "" {
			_ = reopened.Migrator().DropTable(&database.Session{}, &database.Challenge{}, &database.Project{}, &database.YuanyuAccount{}, &database.EncryptedAPIKeys{}, &database.SystemSetup{}, &database.User{}, &database.StorageQuota{}, &database.ConfigurationError{})
		}
		newSQL.Close()
	})
}

type relayTransport struct {
	body   []byte
	t      *testing.T
	called bool
	status int
}

func (r *relayTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	r.called = true
	if req.Body != nil {
		r.body, _ = io.ReadAll(req.Body)
	}
	assert.Equal(r.t, "yuanyuapi.cyanyuu.com", req.URL.Host)
	assert.Equal(r.t, "Bearer private-key", req.Header.Get("Authorization"))
	if r.status != 0 {
		return &http.Response{StatusCode: r.status, Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(strings.NewReader(`{"error":{"message":"rejected private-key"}}`))}, nil
	}
	return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(strings.NewReader(`{"data":[]}`))}, nil
}
func TestRelayFixedOriginAndNoOpenProxy(t *testing.T) {
	a, client, _ := fixture(t)
	cookie := loginAs(t, a, a.router(), "relay")
	transport := &relayTransport{t: t}
	client.Transport = transport
	h := a.router()
	req := httptest.NewRequest("GET", "/api/relay/1/v1/models", nil)
	req.AddCookie(cookie)
	req.Header.Set("Authorization", "Bearer private-key")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	assert.Equal(t, 200, w.Code)
	assert.True(t, transport.called)
	transport.status = 401
	rejected := httptest.NewRequest("GET", "/api/relay/1/v1/models", nil)
	rejected.AddCookie(cookie)
	rejected.Header.Set("Authorization", "Bearer private-key")
	rejectedResult := httptest.NewRecorder()
	h.ServeHTTP(rejectedResult, rejected)
	assert.Equal(t, 401, rejectedResult.Code)
	assert.Contains(t, rejectedResult.Body.String(), "UPSTREAM_KEY_REJECTED")
	assert.NotContains(t, rejectedResult.Body.String(), "private-key")
	transport.status = 0
	for _, path := range []string{"/api/relay/http://127.0.0.1/secret", "/api/relay/1/v1/models?url=http://127.0.0.1", "/api/relay/1/v1/users"} {
		transport.called = false
		req = httptest.NewRequest("GET", path, nil)
		req.AddCookie(cookie)
		req.Header.Set("Authorization", "Bearer private-key")
		w = httptest.NewRecorder()
		h.ServeHTTP(w, req)
		assert.GreaterOrEqual(t, w.Code, 400)
		assert.False(t, transport.called)
	}
}

func TestRelayBillingBoundariesAndExactPassthrough(t *testing.T) {
	a, client, _ := fixture(t)
	cookie := loginAs(t, a, a.router(), "relay")
	transport := &relayTransport{t: t}
	client.Transport = transport
	h := a.router()
	for _, test := range []struct {
		name, body string
		valid      bool
	}{
		{"explicit zero and false", `{"model":"x","n":1,"max_tokens":0,"stream":false,"metadata":{"duration":3600}}`, true},
		{"string video duration", `{"model":"wan3.0-video","seconds":"5","parameters":{"duration":5}}`, true},
		{"max bounds", `{"n":128,"max_tokens":1073741823,"parameters":{"seconds":1}}`, true},
		{"negative", `{"n":-1}`, false}, {"zero count", `{"n":0}`, false}, {"fraction", `{"metadata":{"n":1.5}}`, false}, {"huge unsigned", `{"parameters":{"duration":18446744073686646784}}`, false}, {"tokens overflow", `{"max_output_tokens":1073741824}`, false}, {"nested array", `{"parameters":[{"seconds":3601}]}`, false}, {"trailing json", `{"n":1}{"n":999}`, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			transport.called = false
			req := httptest.NewRequest("POST", "/api/relay/1/v1/images/generations", strings.NewReader(test.body))
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Origin", a.cfg.Origin)
			req.AddCookie(cookie)
			req.Header.Set("Authorization", "Bearer private-key")
			w := httptest.NewRecorder()
			h.ServeHTTP(w, req)
			if test.valid {
				assert.Equal(t, 200, w.Code, w.Body.String())
				assert.True(t, transport.called)
				assert.Equal(t, test.body, string(transport.body))
			} else {
				assert.Equal(t, 400, w.Code, w.Body.String())
				assert.False(t, transport.called)
			}
		})
	}
	for _, invalid := range []bool{false, true} {
		var b bytes.Buffer
		m := multipart.NewWriter(&b)
		require.NoError(t, m.WriteField("seconds", "10"))
		if invalid {
			require.NoError(t, m.WriteField("seconds", "-1"))
		}
		require.NoError(t, m.WriteField("metadata", `{"n":1,"max_tokens":0}`))
		file, e := m.CreateFormFile("image", "ref.png")
		require.NoError(t, e)
		_, e = file.Write([]byte{0, 1, 2, 3})
		require.NoError(t, e)
		require.NoError(t, m.Close())
		expected := append([]byte{}, b.Bytes()...)
		req := httptest.NewRequest("POST", "/api/relay/1/v1/videos", &b)
		req.Header.Set("Content-Type", m.FormDataContentType())
		req.Header.Set("Origin", a.cfg.Origin)
		req.AddCookie(cookie)
		req.Header.Set("Authorization", "Bearer private-key")
		transport.called = false
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if invalid {
			assert.Equal(t, 400, w.Code)
			assert.False(t, transport.called)
		} else {
			assert.Equal(t, 200, w.Code, w.Body.String())
			assert.Equal(t, expected, transport.body)
		}
	}
}

func TestConfigurationErrorsExcludeCredentials(t *testing.T) {
	a, _, _ := fixture(t)
	h := a.router()
	cookie := loginAs(t, a, h, "diagnostics")
	payload := map[string]any{"code": "KEY_STORAGE_FAILED", "apiKey": "secret-not-for-logs", "message": "private upstream body"}
	w := request(t, h, "POST", "/api/configuration-errors", payload, cookie)
	require.Equal(t, 201, w.Code, w.Body.String())
	var events []database.ConfigurationError
	require.NoError(t, a.db.Find(&events).Error)
	require.Len(t, events, 1)
	assert.Equal(t, "KEY_STORAGE_FAILED", events[0].Code)
	assert.Equal(t, testUserIDs[cookie.Value], strconv.FormatUint(uint64(events[0].UserID), 10))
	b, e := common.Marshal(events)
	require.NoError(t, e)
	assert.NotContains(t, string(b), "secret-not-for-logs")
	assert.NotContains(t, string(b), "private upstream body")
	assert.Equal(t, 400, request(t, h, "POST", "/api/configuration-errors", map[string]string{"code": "secret-not-for-logs"}, cookie).Code)
	req := httptest.NewRequest("GET", "/api/relay/1/v1/models", nil)
	req.AddCookie(cookie)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	assert.Equal(t, 401, rec.Code)
	require.NoError(t, a.db.Find(&events).Error)
	require.Len(t, events, 2)
	assert.Equal(t, "MODEL_LIST_AUTH", events[1].Code)
	assert.Equal(t, 401, events[1].HTTPStatus)
	// Represent the prior schema, which had diagnostic rows but no account binding.
	require.NoError(t, a.db.Migrator().DropColumn(&database.ConfigurationError{}, "UserID"))
	require.NoError(t, a.db.Migrator().DropColumn(&database.User{}, "Admin"))
	require.NoError(t, a.db.Migrator().DropColumn(&database.User{}, "Disabled"))
	sqlDB, e := a.db.DB()
	require.NoError(t, e)
	require.NoError(t, sqlDB.Close())
	reopened, e := database.Open(*a.cfg)
	require.NoError(t, e)
	owner := database.User{Email: "owner@example.com", Password: account.HashPassword("a reliable private passphrase!42"), Verified: true, Admin: true}
	require.NoError(t, reopened.Create(&owner).Error)
	require.NoError(t, reopened.Model(&database.SystemSetup{}).Where("id = ?", 1).Update("initialized", true).Error)
	require.NoError(t, reopened.Find(&events).Error)
	assert.Len(t, events, 2)
	client := &http.Client{Transport: &yuanyuAuthTransport{t: t, users: map[string]uint{}, tokens: map[string]uint{}}}
	restarted := newApp(a.cfg, reopened, client, nil)
	h = restarted.router()
	cookie = loginAs(t, restarted, h, "writer")
	w = request(t, h, "POST", "/api/configuration-errors", payload, cookie)
	require.Equal(t, 201, w.Code, w.Body.String())
	var latest database.ConfigurationError
	require.NoError(t, reopened.Last(&latest).Error)
	assert.Equal(t, testUserIDs[cookie.Value], strconv.FormatUint(uint64(latest.UserID), 10))
	again, e := database.Open(*a.cfg)
	require.NoError(t, e)
	var retained int64
	require.NoError(t, again.Model(&database.ConfigurationError{}).Count(&retained).Error)
	assert.EqualValues(t, 3, retained)
	againSQL, e := again.DB()
	require.NoError(t, e)
	require.NoError(t, againSQL.Close())
	newSQL, e := reopened.DB()
	require.NoError(t, e)
	t.Cleanup(func() {
		if a.cfg.TablePrefix != "" {
			_ = reopened.Migrator().DropTable(&database.Session{}, &database.Challenge{}, &database.Project{}, &database.YuanyuAccount{}, &database.EncryptedAPIKeys{}, &database.SystemSetup{}, &database.User{}, &database.StorageQuota{}, &database.ConfigurationError{})
		}
		newSQL.Close()
	})
}
