package database

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/glebarez/sqlite"
	"go-quick/internal/model"
	"gorm.io/gorm"
)

func Open() (*gorm.DB, string, error) {
	path, err := databasePath()
	if err != nil {
		return nil, "", err
	}
	if path != ":memory:" {
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			return nil, "", fmt.Errorf("create database directory: %w", err)
		}
	}

	db, err := gorm.Open(sqlite.Open(path), &gorm.Config{})
	if err != nil {
		return nil, "", fmt.Errorf("open SQLite database: %w", err)
	}
	// A single connection serializes writes from HTTP handlers and the media worker.
	sqlDB, err := db.DB()
	if err != nil {
		return nil, "", err
	}
	sqlDB.SetMaxOpenConns(1)
	if err := db.AutoMigrate(&model.AppSetting{}, &model.Video{}, &model.User{},
		&model.Project{}, &model.Asset{}, &model.EditTask{}); err != nil {
		_ = sqlDB.Close()
		return nil, "", fmt.Errorf("migrate database: %w", err)
	}
	return db, path, nil
}

func databasePath() (string, error) {
	if path := os.Getenv("GO_QUICK_DB"); path != "" {
		return path, nil
	}
	configDir, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("locate user config directory: %w", err)
	}
	return filepath.Join(configDir, "go-quick", "go-quick.db"), nil
}
