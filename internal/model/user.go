package model

import "time"

type User struct {
	ID                 uint   `gorm:"primaryKey"`
	Username           string `gorm:"not null;uniqueIndex"`
	Role               string `gorm:"not null"`
	PasswordHash       []byte `gorm:"not null" json:"-"`
	PasswordSalt       []byte `gorm:"not null" json:"-"`
	PasswordIterations int    `gorm:"not null" json:"-"`
	CreatedAt          time.Time
	UpdatedAt          time.Time
}
