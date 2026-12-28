// Source: getarcaneapp/arcane/backend/internal/backup/service.go
// Revision: 095cb778daba1034e2a39961199e712a75d4ba29
// Retrieved: 2026-10-13
// License: BSD-3-Clause
// Deviations: Local module namespace; functional cut: removed S3 backup destinations.

// Package backup owns the shared Rustic backup engine used by volume and
// system backups: typed repository operations, per-repository serialization
// and durable run admission.
package backup

import (
	"context"
	"errors"
	"fmt"
	"github.com/florianfinn/docklet-next/backend/internal/backup/keyformat"
	"github.com/florianfinn/docklet-next/backend/internal/database"
	"go.getarcane.app/sys/crypto"
	"gorm.io/gorm"
	"time"
)

var (
	ErrRecoveryKeyNotConfigured = errors.New("recovery key is not configured")
	// ErrRecoveryKeyUnreadable means a stored key that this hub's encryption key does not open.
	ErrRecoveryKeyUnreadable = errors.New("recovery key cannot be decrypted")
	ErrPolicyValidation      = errors.New("backup.invalid_policy")
	// RecoveryKeyFormat is 8 hyphenated groups of 6 base32 characters, used verbatim as the Rustic password.
	RecoveryKeyFormat = keyformat.RecoveryKeyFormat
)

func ValidateRecoveryKey(key string) error { return keyformat.ValidateRecoveryKey(key) }
func GenerateRecoveryKey() (string, error) { return keyformat.GenerateRecoveryKey() }

// RecoveryKeyStore persists the recovery key shared by the system and volume backup domains.
type RecoveryKeyStore struct {
	db *database.DB
	id string
}

func NewRecoveryKeyStore(db *database.DB) *RecoveryKeyStore {
	return &RecoveryKeyStore{db: db, id: RecoveryKeyConfigID}
}

// hubCopyKeyConfigID is the row of the Hub copy key, beside the one of the volume repositories.
const hubCopyKeyConfigID = "hub-copy"

// ForHubCopies returns the store of the key that encrypts Hub archives on backup targets.
func (s *RecoveryKeyStore) ForHubCopies() *RecoveryKeyStore {
	return &RecoveryKeyStore{db: s.db, id: hubCopyKeyConfigID}
}

func (s *RecoveryKeyStore) Configured(ctx context.Context) (bool, error) {
	var count int64
	if err := s.db.WithContext(ctx).Model(&SystemBackupRecoveryConfig{}).
		Where("id = ? AND encrypted_recovery_key <> ''", s.id).Count(&count).Error; err != nil {
		return false, fmt.Errorf("failed to load recovery key status: %w", err)
	}
	return count > 0, nil
}

// Get returns the decrypted recovery key or ErrRecoveryKeyNotConfigured.
func (s *RecoveryKeyStore) Get(ctx context.Context) (string, error) {
	var config SystemBackupRecoveryConfig
	if err := s.db.WithContext(ctx).
		Where("id = ? AND encrypted_recovery_key <> ''", s.id).
		First(&config).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return "", ErrRecoveryKeyNotConfigured
		}
		return "", fmt.Errorf("failed to load recovery key: %w", err)
	}
	key, err := crypto.Decrypt(config.EncryptedRecoveryKey)
	if err != nil {
		return "", errors.Join(ErrRecoveryKeyUnreadable, err)
	}
	return key, nil
}

func (s *RecoveryKeyStore) Set(ctx context.Context, recoveryKey string) error {
	if err := ValidateRecoveryKey(recoveryKey); err != nil {
		return err
	}
	encrypted, err := crypto.Encrypt(recoveryKey)
	if err != nil {
		return fmt.Errorf("failed to encrypt recovery key: %w", err)
	}
	config := SystemBackupRecoveryConfig{ID: s.id, EncryptedRecoveryKey: encrypted}
	if saveRecoveryKeyErr := s.db.WithContext(ctx).Save(&config).Error; saveRecoveryKeyErr != nil {
		return fmt.Errorf("failed to save recovery key: %w", saveRecoveryKeyErr)
	}
	return nil
}

// Viewed reports whether somebody has opened the key since it was set.
func (s *RecoveryKeyStore) Viewed(ctx context.Context) (bool, error) {
	var count int64
	err := s.db.WithContext(ctx).Model(&SystemBackupRecoveryConfig{}).Where("id = ? AND viewed_at IS NOT NULL", s.id).Count(&count).Error
	return count > 0, err
}

func (s *RecoveryKeyStore) MarkViewed(ctx context.Context) error {
	return s.db.WithContext(ctx).Model(&SystemBackupRecoveryConfig{}).Where("id = ?", s.id).Update("viewed_at", time.Now().UTC()).Error
}
