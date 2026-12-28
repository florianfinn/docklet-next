// Source: docklet-next/docs/design/hub-backup.md
// Revision: 683ece788490b825ad2bbbedb2245e5ea25a1fa7
// Retrieved: 2026-12-27
// License: Apache-2.0
// Deviations: Original encryption of Hub archives on backup targets in the age format.

package backup

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"strings"
	"sync"

	"filippo.io/age"

	sharedbackup "github.com/florianfinn/docklet-next/backend/internal/backup"
	"github.com/florianfinn/docklet-next/backend/internal/event"
	backuptypes "github.com/florianfinn/docklet-next/types/backup"
)

const (
	encryptedSuffix = ".age"
	ageIntro        = "age-encryption.org/v1\n"
	// The key has 240 random bits, so a slow key derivation adds nothing. An uploaded archive may ask for
	// more work, up to about 64 MiB of memory.
	copyWorkFactor    = 10
	maxCopyWorkFactor = 16
	// maxEncryptionOverhead covers the header and 16 bytes per started 64 KiB of a 2 GiB archive.
	maxEncryptionOverhead = 1 << 20
)

var (
	errCopyKey            = errors.New("backup.copy.key-unavailable")
	errArchiveKeyRequired = errors.New("backup.archive_key_required")
	errArchiveKeyInvalid  = errors.New("backup.archive_key_invalid")
)

// hubCopies is the state of archive copies beside their records.
type hubCopies struct {
	keyMu     sync.Mutex
	replaceMu sync.Mutex
	deriveMu  sync.Mutex
	events    *event.EventService
}

// SetEvents connects the audit log, which records every view of the key.
func (s *Service) SetEvents(events *event.EventService) { s.copies.events = events }

func (s *Service) describeCopies(ctx context.Context, result *backuptypes.SystemBackupPolicyCollection) (err error) {
	if result.CopyKey, err = s.copyKeyStatus(ctx); err != nil {
		return err
	}
	result.PlainCopies, err = s.PlainCopies(ctx)
	return err
}

func (s *Service) copyKeys() *sharedbackup.RecoveryKeyStore { return s.recoveryKeys.ForHubCopies() }

// ensureCopyKey creates the key once. Callers hold no transaction.
func (s *Service) ensureCopyKey(ctx context.Context) error {
	s.copies.keyMu.Lock()
	defer s.copies.keyMu.Unlock()
	if configured, err := s.copyKeys().Configured(ctx); err != nil || configured {
		return err
	}
	key, err := sharedbackup.GenerateRecoveryKey()
	if err != nil {
		return err
	}
	return s.copyKeys().Set(ctx, key)
}

// repairCopyKey runs when a person saves a schedule with a target. After a restore under another
// encryption key the stored key is lost, and only a new one makes copies possible again. Startup and the
// copy itself never replace a key, so a wrong environment file cannot do it silently.
func (s *Service) repairCopyKey(ctx context.Context) error {
	if err := s.ensureCopyKey(ctx); err != nil {
		return err
	}
	s.copies.keyMu.Lock()
	defer s.copies.keyMu.Unlock()
	if _, err := s.copyKeys().Get(ctx); !errors.Is(err, sharedbackup.ErrRecoveryKeyUnreadable) {
		return err
	}
	slog.WarnContext(ctx, "The Hub copy key was not readable and is replaced by a new one; older copies need the former key")
	key, err := sharedbackup.GenerateRecoveryKey()
	if err != nil {
		return err
	}
	return s.copyKeys().Set(ctx, key)
}

// ensureCopyKeyForPolicies gives schedules of earlier versions that already copy their key.
func (s *Service) ensureCopyKeyForPolicies(ctx context.Context, policies []backuptypes.SystemBackupPolicy) {
	for _, policy := range policies {
		if policy.TargetID == "" {
			continue
		}
		if err := s.ensureCopyKey(ctx); err != nil {
			slog.ErrorContext(ctx, "Hub copy key could not be created", "code", errCopyKey.Error())
		}
		return
	}
}

// CopyKey returns the key for a person who may restore, and records that it was seen.
func (s *Service) CopyKey(ctx context.Context) (string, error) {
	key, err := s.copyKeys().Get(ctx)
	if err != nil {
		return "", err
	}
	return key, s.copyKeys().MarkViewed(ctx)
}

func (s *Service) copyKeyStatus(ctx context.Context) (backuptypes.SystemBackupCopyKey, error) {
	if s.recoveryKeys == nil {
		return backuptypes.SystemBackupCopyKey{}, nil
	}
	configured, err := s.copyKeys().Configured(ctx)
	if err != nil {
		return backuptypes.SystemBackupCopyKey{}, err
	}
	viewed, err := s.copyKeys().Viewed(ctx)
	return backuptypes.SystemBackupCopyKey{Configured: configured, Viewed: viewed}, err
}

// encryptedCopy prepares the encrypted form of an archive and its exact size, which a tar header needs
// before the content.
func (s *Service) encryptedCopy(ctx context.Context, size int64) (encrypt func(io.Writer) (io.WriteCloser, error), encryptedSize int64, err error) {
	if err := s.ensureCopyKey(ctx); err != nil {
		return nil, 0, errCopyKey
	}
	key, err := s.copyKeys().Get(ctx)
	if err != nil {
		return nil, 0, errCopyKey // Never fall back to a plain copy.
	}
	recipient, err := age.NewScryptRecipient(key)
	if err != nil {
		return nil, 0, errCopyKey
	}
	recipient.SetWorkFactor(copyWorkFactor)
	encrypt = func(w io.Writer) (io.WriteCloser, error) { return age.Encrypt(w, recipient) }
	// The header has a fixed length and is written at once; the content adds 16 bytes per started chunk.
	var header bytes.Buffer
	if _, err := encrypt(&header); err != nil {
		return nil, 0, errCopyKey
	}
	const chunk = 64 << 10
	return encrypt, int64(header.Len()) + size + 16*max(1, (size+chunk-1)/chunk), nil
}

func encryptArchive(w io.Writer, plain io.Reader, size int64, encrypt func(io.Writer) (io.WriteCloser, error)) error {
	encrypted, err := encrypt(w)
	if err != nil {
		return err
	}
	if _, err = io.CopyN(encrypted, plain, size); err != nil {
		return err
	}
	return encrypted.Close()
}

// serialIdentity limits uploads to one key derivation at a time: each may take 64 MiB, and it runs
// before the upload is admitted.
type serialIdentity struct {
	age.Identity
	mu *sync.Mutex
}

func (i serialIdentity) Unwrap(stanzas []*age.Stanza) ([]byte, error) {
	i.mu.Lock()
	defer i.mu.Unlock()
	return i.Identity.Unwrap(stanzas)
}

// openUpload returns the plain archive of an upload. An encrypted one opens with the key of this Hub or
// with the key that came with the request.
func (s *Service) openUpload(ctx context.Context, reader io.Reader, key string) (io.Reader, error) {
	buffered := bufio.NewReader(reader)
	if intro, _ := buffered.Peek(len(ageIntro)); string(intro) != ageIntro {
		return buffered, nil
	}
	var identities []age.Identity
	add := func(key string) {
		if identity, err := age.NewScryptIdentity(key); err == nil {
			identity.SetMaxWorkFactor(maxCopyWorkFactor)
			identities = append(identities, serialIdentity{identity, &s.copies.deriveMu})
		}
	}
	if s.recoveryKeys != nil {
		if own, err := s.copyKeys().Get(ctx); err == nil {
			add(own)
		}
	}
	missing := errArchiveKeyRequired
	if key != "" {
		add(key)
		missing = errArchiveKeyInvalid
	}
	if len(identities) == 0 {
		return nil, missing
	}
	plain, err := age.Decrypt(buffered, identities...)
	if _, wrong := errors.AsType[*age.NoIdentityMatchError](err); wrong {
		return nil, missing
	}
	if err != nil {
		return nil, errInvalidArchive
	}
	return plain, nil
}

// onlyEncrypted reports an encrypted archive that lies in the backup folder without its plain form.
func onlyEncrypted(encrypted string) bool {
	if _, err := os.Stat(encrypted); err != nil {
		return false
	}
	_, err := os.Stat(strings.TrimSuffix(encrypted, encryptedSuffix))
	return errors.Is(err, os.ErrNotExist)
}
