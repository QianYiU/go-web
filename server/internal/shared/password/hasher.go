// Package password implements the shared password policy and stored credential formats.
package password

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"regexp"
	"strings"

	"golang.org/x/crypto/bcrypt"
	"golang.org/x/crypto/scrypt"
)

type WriteMode string

const (
	WriteModeLegacy   WriteMode = "legacy"
	WriteModeScryptV1 WriteMode = "scrypt-v1"

	bcryptCost      = 10
	bcryptMaxLength = 72
	dummyBcrypt     = "$2b$10$XAGZn72O0InQ3TFty89ZWeSI/.llbJ8MnVLKe9RU51Up30PbTNAAm"

	scryptPrefix = "$scrypt$v1$65536$8$2$"
	scryptN      = 65536
	scryptR      = 8
	scryptP      = 2
	saltSize     = 16
	keySize      = 32
)

var (
	// The final salt and checksum characters must have zero unused bits,
	// matching bcrypt comparisons in Nest's native bcrypt package.
	bcryptFormat   = regexp.MustCompile(`^\$2[ab]\$(0[4-9]|[12][0-9]|3[01])\$[./A-Za-z0-9]{21}[.Oeu][./A-Za-z0-9]{30}[.CGKOSWaeimquy26]$`)
	scryptEncoding = base64.RawURLEncoding.Strict()
	dummySalt      = [saltSize]byte{0x57, 0x57, 0x57, 0x57, 0x57, 0x57, 0x57, 0x57, 0x57, 0x57, 0x57, 0x57, 0x57, 0x57, 0x57, 0x57}
	errWriteMode   = errors.New("PASSWORD_HASH_WRITE_MODE must be legacy or scrypt-v1")
)

func ParseWriteMode(value string) (WriteMode, error) {
	switch WriteMode(value) {
	case "", WriteModeLegacy:
		return WriteModeLegacy, nil
	case WriteModeScryptV1:
		return WriteModeScryptV1, nil
	default:
		return "", errWriteMode
	}
}

type Hasher struct {
	mode          WriteMode
	scryptKey     func(password, salt []byte, N, r, p, keyLength int) ([]byte, error)
	bcryptCompare func(hashedPassword, password []byte) error
}

func NewHasher(mode WriteMode) *Hasher {
	return &Hasher{
		mode:          mode,
		scryptKey:     scrypt.Key,
		bcryptCompare: bcrypt.CompareHashAndPassword,
	}
}

type LoginResult struct {
	Valid        bool
	UpgradedHash string
}

// Hash uses the configured write mode. Call Validate before accepting a new
// user-supplied password.
func (h *Hasher) Hash(ctx context.Context, plaintext string) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	switch h.mode {
	case "", WriteModeLegacy:
		hash, err := bcrypt.GenerateFromPassword(bcryptInput(plaintext), bcryptCost)
		if err != nil {
			return "", err
		}
		if err := ctx.Err(); err != nil {
			return "", err
		}
		// x/crypto writes $2a$, whose bytes match Node bcrypt's $2b$ for
		// inputs limited to 72 bytes.
		hash[2] = 'b'
		return string(hash), nil
	case WriteModeScryptV1:
		salt := randomSalt()
		key, err := h.derive(ctx, plaintext, salt[:])
		if err != nil {
			return "", err
		}
		return encodeScrypt(salt[:], key), nil
	default:
		return "", errWriteMode
	}
}

// Verify accepts either stored format without applying the new-password policy.
func (h *Hasher) Verify(ctx context.Context, plaintext, encoded string) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	if salt, expected, ok := parseScrypt(encoded); ok {
		key, err := h.derive(ctx, plaintext, salt)
		if err != nil {
			return false, err
		}
		return subtle.ConstantTimeCompare(key, expected) == 1, nil
	}
	if bcryptFormat.MatchString(encoded) {
		return h.compare(ctx, plaintext, encoded)
	}
	return false, nil
}

// VerifyForLogin runs one scrypt derivation and one bcrypt comparison for
// successful, failed, malformed and unknown-account attempts. An empty encoded
// value represents an unknown account. An upgrade candidate must only be
// persisted if the compared hash is still current.
func (h *Hasher) VerifyForLogin(ctx context.Context, plaintext, encoded string) (LoginResult, error) {
	if err := ctx.Err(); err != nil {
		return LoginResult{}, err
	}
	bcryptHash := dummyBcrypt
	legacy := bcryptFormat.MatchString(encoded)
	scryptSalt, expected, modern := parseScrypt(encoded)
	if !modern {
		salt := dummySalt
		if legacy {
			bcryptHash = encoded
			salt = randomSalt()
		}
		scryptSalt = salt[:]
	}

	key, err := h.derive(ctx, plaintext, scryptSalt)
	if err != nil {
		return LoginResult{}, err
	}
	bcryptValid, err := h.compare(ctx, plaintext, bcryptHash)
	if err != nil {
		return LoginResult{}, err
	}
	if modern {
		return LoginResult{Valid: subtle.ConstantTimeCompare(key, expected) == 1}, nil
	}
	if legacy && bcryptValid {
		result := LoginResult{Valid: true}
		if h.mode == WriteModeScryptV1 {
			result.UpgradedHash = encodeScrypt(scryptSalt, key)
		}
		return result, nil
	}
	return LoginResult{}, nil
}

func (h *Hasher) derive(ctx context.Context, plaintext string, salt []byte) ([]byte, error) {
	if err := processCapacity.acquire(ctx); err != nil {
		return nil, err
	}
	defer processCapacity.release()

	if err := ctx.Err(); err != nil {
		return nil, err
	}
	// x/crypto/scrypt cannot stop in flight. Hold the permit until it returns.
	key, err := h.scryptKey([]byte(plaintext), salt, scryptN, scryptR, scryptP, keySize)
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return key, nil
}

func (h *Hasher) compare(ctx context.Context, plaintext, encoded string) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	err := h.bcryptCompare([]byte(encoded), bcryptInput(plaintext))
	if ctxErr := ctx.Err(); ctxErr != nil {
		return false, ctxErr
	}
	if errors.Is(err, bcrypt.ErrMismatchedHashAndPassword) {
		return false, nil
	}
	return err == nil, err
}

func bcryptInput(plaintext string) []byte {
	// Nest's bcrypt truncates UTF-8 bytes, even within a multibyte character.
	return []byte(plaintext[:min(len(plaintext), bcryptMaxLength)])
}

func randomSalt() [saltSize]byte {
	var salt [saltSize]byte
	rand.Read(salt[:])
	return salt
}

func encodeScrypt(salt, key []byte) string {
	return scryptPrefix + scryptEncoding.EncodeToString(salt) + "$" + scryptEncoding.EncodeToString(key)
}

func parseScrypt(encoded string) (salt, key []byte, ok bool) {
	fields, found := strings.CutPrefix(encoded, scryptPrefix)
	if !found {
		return nil, nil, false
	}
	saltField, keyField, found := strings.Cut(fields, "$")
	if !found || len(saltField) != scryptEncoding.EncodedLen(saltSize) ||
		len(keyField) != scryptEncoding.EncodedLen(keySize) {
		return nil, nil, false
	}
	salt, saltErr := scryptEncoding.DecodeString(saltField)
	key, keyErr := scryptEncoding.DecodeString(keyField)
	if saltErr != nil || keyErr != nil || len(salt) != saltSize || len(key) != keySize {
		return nil, nil, false
	}
	return salt, key, true
}
