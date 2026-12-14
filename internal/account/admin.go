package account

import (
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"

	"go-quick/internal/model"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	adminID            = 1
	adminRole          = "admin"
	passwordIterations = 600_000
)

func Admin(db *gorm.DB) (model.User, error) {
	var user model.User
	err := db.Where("id = ? AND role = ?", adminID, adminRole).Limit(1).Find(&user).Error
	return user, err
}

func CreateAdmin(db *gorm.DB, username, password string) (bool, error) {
	salt := make([]byte, 16)
	_, _ = rand.Read(salt)
	hash, err := pbkdf2.Key(sha256.New, password, salt, passwordIterations, sha256.Size)
	if err != nil {
		return false, err
	}
	user := model.User{
		ID: adminID, Username: username, Role: adminRole,
		PasswordHash: hash, PasswordSalt: salt, PasswordIterations: passwordIterations,
	}
	result := db.Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "id"}}, DoNothing: true,
	}).Create(&user)
	return result.RowsAffected == 1, result.Error
}

func Verify(user model.User, username, password string) bool {
	hash, err := pbkdf2.Key(sha256.New, password, user.PasswordSalt, user.PasswordIterations, sha256.Size)
	return err == nil && subtle.ConstantTimeCompare(hash, user.PasswordHash) == 1 && username == user.Username
}
