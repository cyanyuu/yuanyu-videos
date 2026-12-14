package account

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"io"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"yuanyu-studio/backend/internal/common"
	"yuanyu-studio/backend/internal/database"
	"yuanyu-studio/backend/internal/httpx"
)

func (a *Service) encryptAPIKeys(userID uint, channels []any) (string, error) {
	if len(a.cfg.APIKeyEncryptionKey) != 32 {
		return "", errors.New("server key encryption is not configured")
	}
	plaintext, err := common.Marshal(channels)
	if err != nil {
		return "", err
	}
	block, err := aes.NewCipher(a.cfg.APIKeyEncryptionKey)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", err
	}
	aad := []byte(fmt.Sprintf("yuanyu-studio:api-keys:v1:user:%d", userID))
	sealed := gcm.Seal(nonce, nonce, plaintext, aad)
	return "v1:" + base64.RawURLEncoding.EncodeToString(sealed), nil
}

func (a *Service) DecryptAPIKeys(userID uint, encoded string) ([]byte, error) {
	if len(a.cfg.APIKeyEncryptionKey) != 32 {
		return nil, errors.New("server key encryption is not configured")
	}
	if len(encoded) <= 3 || encoded[:3] != "v1:" {
		return nil, errors.New("unsupported encrypted key format")
	}
	sealed, err := base64.RawURLEncoding.DecodeString(encoded[3:])
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(a.cfg.APIKeyEncryptionKey)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	if len(sealed) < gcm.NonceSize()+gcm.Overhead() {
		return nil, errors.New("encrypted key data is incomplete")
	}
	nonce, ciphertext := sealed[:gcm.NonceSize()], sealed[gcm.NonceSize():]
	aad := []byte(fmt.Sprintf("yuanyu-studio:api-keys:v1:user:%d", userID))
	return gcm.Open(nil, nonce, ciphertext, aad)
}

func (a *Service) GetAPIKeys(c *gin.Context) {
	user := httpx.User(c)
	var stored database.EncryptedAPIKeys
	err := a.db.First(&stored, "user_id = ?", user.ID).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		httpx.JSON(c, 200, gin.H{"channels": nil})
		return
	}
	if err != nil {
		httpx.Fail(c, 503, "API key storage unavailable")
		return
	}
	plaintext, err := a.DecryptAPIKeys(user.ID, stored.Ciphertext)
	if err != nil {
		httpx.Fail(c, 503, "API key storage could not be decrypted")
		return
	}
	var channels []any
	if common.Unmarshal(plaintext, &channels) != nil {
		httpx.Fail(c, 503, "API key storage is invalid")
		return
	}
	httpx.JSON(c, 200, gin.H{"channels": channels})
}

func (a *Service) SaveAPIKeys(c *gin.Context) {
	var input struct {
		Channels []any `json:"channels"`
	}
	if !httpx.DecodeJSON(c, &input) {
		return
	}
	user := httpx.User(c)
	ciphertext, err := a.encryptAPIKeys(user.ID, input.Channels)
	if err != nil {
		httpx.Fail(c, 503, "API key encryption is unavailable")
		return
	}
	record := database.EncryptedAPIKeys{UserID: user.ID, Ciphertext: ciphertext}
	if err := a.db.Save(&record).Error; err != nil {
		httpx.Fail(c, 503, "API key storage unavailable")
		return
	}
	httpx.JSON(c, 200, gin.H{"message": "API keys saved"})
}
