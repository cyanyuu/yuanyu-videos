package database

import (
	"time"
)

type User struct {
	ID uint `gorm:"primaryKey" json:"id"`
	// Local accounts use an email; upstream accounts use a reserved provider:subject identity.
	Email       string    `gorm:"size:254;uniqueIndex" json:"email"`
	LoginName   *string   `gorm:"size:64;uniqueIndex" json:"-"`
	Password    string    `gorm:"size:512" json:"-"`
	AuthVersion uint      `json:"-"`
	Verified    bool      `json:"-"`
	Disabled    bool      `json:"-"`
	Admin       bool      `json:"-"`
	UsedBytes   int64     `json:"-"`
	CreatedAt   time.Time `json:"-"`
}
type SystemSetup struct {
	ID          uint `gorm:"primaryKey"`
	Initialized bool
}
type YuanyuAccount struct {
	ID       uint   `gorm:"primaryKey"`
	UserID   uint   `gorm:"uniqueIndex"`
	YuanyuID uint   `gorm:"uniqueIndex"`
	Username string `gorm:"size:100"`
	Email    string `gorm:"size:254"`
}
type EncryptedAPIKeys struct {
	UserID     uint   `gorm:"primaryKey"`
	Ciphertext string `gorm:"type:text;not null"`
	UpdatedAt  time.Time
}
type Session struct {
	AuthVersion                    uint
	ID                             string `gorm:"size:64;primaryKey"`
	UserID                         uint   `gorm:"index"`
	CreatedAt, LastSeen, ExpiresAt time.Time
}
type Challenge struct {
	PendingPassword string `gorm:"size:512"`
	ID              string `gorm:"size:64;primaryKey"`
	UserID          uint   `gorm:"index"`
	Kind            string `gorm:"size:16"`
	ExpiresAt       time.Time
}
type Project struct {
	ID        string    `gorm:"size:80;primaryKey" json:"id"`
	UserID    uint      `gorm:"index" json:"-"`
	Name      string    `gorm:"size:200" json:"name"`
	Revision  int64     `json:"revision"`
	Size      int64     `json:"size"`
	Filename  string    `gorm:"size:100" json:"-"`
	UpdatedAt time.Time `json:"updatedAt"`
}
type StorageQuota struct {
	ID        uint `gorm:"primaryKey"`
	UsedBytes int64
}

// Configuration failures contain fixed diagnostic codes only, never credentials or upstream bodies.
type ConfigurationError struct {
	ID         uint   `gorm:"primaryKey"`
	UserID     uint   `gorm:"index"`
	Code       string `gorm:"size:64"`
	HTTPStatus int
	CreatedAt  time.Time `gorm:"index"`
}
