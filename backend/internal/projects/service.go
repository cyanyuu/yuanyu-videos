package projects

import (
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"yuanyu-studio/backend/internal/config"
)

type Service struct {
	cfg         *config.Config
	db          *gorm.DB
	uploadSlots chan struct{}
}

// New 装配项目归档服务，与临时媒体共用上传并发限制。
func New(cfg *config.Config, db *gorm.DB, uploadSlots chan struct{}) *Service {
	return &Service{cfg: cfg, db: db, uploadSlots: uploadSlots}
}

// Limits 返回界面展示的项目和存储配额。
func Limits(cfg *config.Config) gin.H {
	return gin.H{"projects": cfg.Projects, "userBytes": cfg.UserBytes, "totalBytes": cfg.TotalBytes, "imageBytes": cfg.ImageBytes, "videoBytes": cfg.VideoBytes}
}
