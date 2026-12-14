package database

import (
	"errors"
	"github.com/glebarez/sqlite"
	"gorm.io/driver/mysql"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"gorm.io/gorm/logger"
	"gorm.io/gorm/schema"
	"yuanyu-studio/backend/internal/config"
)

// LockForUpdate 在支持行锁的数据库中锁定待更新记录，SQLite 沿用事务和单连接配置。
func LockForUpdate(tx *gorm.DB) *gorm.DB {
	if tx.Dialector.Name() == "sqlite" {
		return tx
	}
	return tx.Clauses(clause.Locking{Strength: "UPDATE"})
}

// Open 连接数据库、迁移表结构并初始化系统记录。
func Open(c config.Config) (*gorm.DB, error) {
	var dial gorm.Dialector
	switch c.Driver {
	case "sqlite":
		dial = sqlite.Open(c.DSN)
	case "mysql":
		dial = mysql.Open(c.DSN)
	case "postgres":
		dial = postgres.Open(c.DSN)
	default:
		return nil, errors.New("invalid DATABASE_DRIVER")
	}
	db, e := gorm.Open(dial, &gorm.Config{Logger: logger.Default.LogMode(logger.Silent), NamingStrategy: schema.NamingStrategy{TablePrefix: c.TablePrefix}})
	if e != nil {
		return nil, e
	}
	sqlDB, e := db.DB()
	if e != nil {
		return nil, e
	}
	if c.Driver == "sqlite" {
		sqlDB.SetMaxOpenConns(1)
	} else {
		sqlDB.SetMaxOpenConns(10)
	}
	if e = db.AutoMigrate(&User{}, &YuanyuAccount{}, &EncryptedAPIKeys{}, &SystemSetup{}, &Session{}, &Challenge{}, &Project{}, &StorageQuota{}, &ConfigurationError{}); e != nil {
		return nil, e
	}
	var setup SystemSetup
	if e = db.First(&setup, 1).Error; errors.Is(e, gorm.ErrRecordNotFound) {
		var admins int64
		if e = db.Model(&User{}).Where("admin = ?", true).Count(&admins).Error; e != nil {
			return nil, e
		}
		if e = db.Create(&SystemSetup{ID: 1, Initialized: admins != 0}).Error; e != nil {
			return nil, e
		}
	} else if e != nil {
		return nil, e
	} else {
		var admins int64
		if e = db.Model(&User{}).Where("admin = ?", true).Count(&admins).Error; e != nil {
			return nil, e
		}
		if e = db.Model(&setup).Update("initialized", admins != 0).Error; e != nil {
			return nil, e
		}
	}
	e = db.Clauses(clause.OnConflict{DoNothing: true}).Create(&StorageQuota{ID: 1}).Error
	return db, e
}
