package password

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	"golang.org/x/crypto/bcrypt"
)

// Generated with the sibling Nest repository's bcrypt package and node:crypto
// using the same parameters as PasswordHasher.
const (
	nodeBcrypt     = "$2b$10$XAGZn72O0InQ3TFty89ZWe5sHE.hsVxAKck/Zx0aJMVopAq.C24lW"
	nodeScrypt     = "$scrypt$v1$65536$8$2$AAECAwQFBgcICQoLDA0ODw$_4546TXF6hYHooHtZ-gWBGFyG9-nQgcfL0Kbjw81q9s"
	nodeLongBcrypt = "$2b$10$XAGZn72O0InQ3TFty89ZWen2whXwCP6phHqj.lBmAsht05yHCJ4La"
	nodeLongScrypt = "$scrypt$v1$65536$8$2$AAECAwQFBgcICQoLDA0ODw$Zl7w9G3uTASvK6r5oTsiYl949CQrf78IykZZCVN5fsE"
	nodeNulBcrypt  = "$2b$10$XAGZn72O0InQ3TFty89ZWekBYttFeq8zr2cXEWSJa75RRmxHOgiUG"
	nodeOldBcrypt  = "$2b$10$XAGZn72O0InQ3TFty89ZWesmqSlCiSJ2pJSNyH.RwtHT/JTpYIzcq"
)

func TestVerifyNestVectors(t *testing.T) {
	h := NewHasher(WriteModeLegacy)
	longPrefix := strings.Repeat("密", 23) + "ab"
	tests := []struct {
		name, plaintext, hash string
		want                  bool
	}{
		{"bcrypt 2b", "NestCross9!", nodeBcrypt, true},
		{"bcrypt 2a", "NestCross9!", "$2a$" + nodeBcrypt[4:], true},
		{"historical password outside new policy", "short", nodeOldBcrypt, true},
		{"bcrypt NUL", "a\x00b12345", nodeNulBcrypt, true},
		{"bcrypt multibyte truncation", longPrefix + "界T5", nodeLongBcrypt, true},
		{"bcrypt collision after byte 72", longPrefix + "紀x8", nodeLongBcrypt, true},
		{"bcrypt difference at byte 72", longPrefix + "船x8", nodeLongBcrypt, false},
		{"scrypt in legacy mode", "NestCross9!", nodeScrypt, true},
		{"scrypt long", longPrefix + "界T5", nodeLongScrypt, true},
		{"scrypt uses bytes after 72", longPrefix + "紀x8", nodeLongScrypt, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := h.Verify(t.Context(), tc.plaintext, tc.hash)
			if err != nil || got != tc.want {
				t.Fatalf("Verify() = %v, %v, want %v", got, err, tc.want)
			}
		})
	}
}

func TestHash(t *testing.T) {
	ctx := t.Context()
	for _, mode := range []WriteMode{WriteModeLegacy, WriteModeScryptV1} {
		t.Run(string(mode), func(t *testing.T) {
			h := NewHasher(mode)
			plaintext := strings.Repeat("𐐀", 99) + "２"
			hash, err := h.Hash(ctx, plaintext)
			if err != nil {
				t.Fatal(err)
			}
			secondHash, err := h.Hash(ctx, plaintext)
			if err != nil {
				t.Fatal(err)
			}
			prefix := "$2b$10$"
			if mode == WriteModeScryptV1 {
				prefix = scryptPrefix
			}
			if !strings.HasPrefix(hash, prefix) || hash == secondHash || len(hash) > 255 {
				t.Fatalf("unexpected hash format or reused salt: %s, %s", hash, secondHash)
			}
			if valid, err := h.Verify(ctx, plaintext, hash); err != nil || !valid {
				t.Fatalf("Verify() = %v, %v", valid, err)
			}
		})
	}
}

func TestVerifyMalformedSkipsBothAlgorithms(t *testing.T) {
	h := NewHasher(WriteModeScryptV1)
	h.scryptKey = func([]byte, []byte, int, int, int, int) ([]byte, error) {
		t.Fatal("malformed hash ran scrypt")
		return nil, nil
	}
	h.bcryptCompare = func([]byte, []byte) error {
		t.Fatal("malformed hash ran bcrypt")
		return nil
	}
	saltEnd := len(scryptPrefix) + 21
	for _, hash := range []string{
		"",
		"garbage",
		strings.Replace(nodeScrypt, "$v1$", "$v2$", 1),
		strings.Replace(nodeScrypt, "$65536$", "$131072$", 1),
		strings.Replace(nodeScrypt, "$8$", "$9$", 1),
		strings.Replace(nodeScrypt, "$2$", "$3$", 1),
		nodeScrypt[:len(nodeScrypt)-1],
		nodeScrypt + "=",
		nodeScrypt + "\n",
		nodeScrypt[:saltEnd] + "x" + nodeScrypt[saltEnd+1:],
		nodeScrypt[:len(nodeScrypt)-1] + "t",
		nodeScrypt[:len(nodeScrypt)-1] + "\n",
		nodeBcrypt[:len(nodeBcrypt)-1],
		nodeBcrypt + "\n",
		"$2x$" + nodeBcrypt[4:],
		"$2b$32$" + nodeBcrypt[7:],
		"$2b$03$" + nodeBcrypt[7:],
		nodeBcrypt[:28] + "f" + nodeBcrypt[29:],
		nodeBcrypt[:len(nodeBcrypt)-1] + "X",
	} {
		if valid, err := h.Verify(t.Context(), "NestCross9!", hash); valid || err != nil {
			t.Fatalf("Verify(%q) = %v, %v", hash, valid, err)
		}
	}
}

func TestLoginUpgradePreservesFullPassword(t *testing.T) {
	ctx := t.Context()
	legacy, modern := NewHasher(WriteModeLegacy), NewHasher(WriteModeScryptV1)
	plaintext := strings.Repeat("密", 23) + "ab界T5"
	result, err := legacy.VerifyForLogin(ctx, plaintext, nodeLongBcrypt)
	if err != nil || result != (LoginResult{Valid: true}) {
		t.Fatalf("legacy VerifyForLogin() = %+v, %v", result, err)
	}
	result, err = modern.VerifyForLogin(ctx, plaintext, nodeLongBcrypt)
	if err != nil || !result.Valid || !strings.HasPrefix(result.UpgradedHash, scryptPrefix) {
		t.Fatalf("modern VerifyForLogin() = %+v, %v", result, err)
	}
	readResult, err := legacy.VerifyForLogin(ctx, plaintext, result.UpgradedHash)
	if err != nil || readResult != (LoginResult{Valid: true}) {
		t.Fatalf("login with upgraded hash = %+v, %v", readResult, err)
	}
	alias := strings.Repeat("密", 23) + "ab紀x8"
	if valid, err := legacy.Verify(ctx, alias, result.UpgradedHash); valid || err != nil {
		t.Fatalf("alias Verify() against scrypt = %v, %v", valid, err)
	}
}

func TestLoginUsesBothAlgorithms(t *testing.T) {
	ctx := t.Context()
	tests := []struct {
		name, encoded, bcryptHash string
		matching                  bool
		valid                     bool
	}{
		{"unknown", "", dummyBcrypt, true, false},
		{"malformed", "garbage", dummyBcrypt, true, false},
		{"modern mismatch", nodeScrypt, dummyBcrypt, false, false},
		{"modern match", nodeScrypt, dummyBcrypt, true, true},
		{"legacy mismatch", nodeBcrypt, nodeBcrypt, false, false},
		{"legacy match", nodeBcrypt, nodeBcrypt, true, true},
	}
	knownSalt, knownKey, ok := parseScrypt(nodeScrypt)
	if !ok {
		t.Fatal("Node scrypt sample did not parse")
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			h := NewHasher(WriteModeScryptV1)
			var order []string
			h.scryptKey = func(password, salt []byte, N, r, p, keyLength int) ([]byte, error) {
				order = append(order, "scrypt")
				if string(password) != "short" || len(salt) != 16 || N != 65536 || r != 8 || p != 2 || keyLength != 32 {
					t.Fatal("incorrect scrypt parameters")
				}
				switch tc.encoded {
				case nodeScrypt:
					if !bytes.Equal(salt, knownSalt) {
						t.Fatal("scrypt verification used the wrong salt")
					}
				case nodeBcrypt:
					if bytes.Equal(salt, dummySalt[:]) {
						t.Fatal("bcrypt upgrade used the dummy salt")
					}
				default:
					if !bytes.Equal(salt, dummySalt[:]) {
						t.Fatal("unknown or malformed account used the wrong salt")
					}
				}
				if tc.matching {
					return knownKey, nil
				}
				return make([]byte, 32), nil
			}
			h.bcryptCompare = func(encoded, plaintext []byte) error {
				order = append(order, "bcrypt")
				if string(encoded) != tc.bcryptHash || string(plaintext) != "short" {
					t.Fatal("bcrypt verification used the wrong hash or plaintext")
				}
				if tc.matching {
					return nil
				}
				return bcrypt.ErrMismatchedHashAndPassword
			}
			result, err := h.VerifyForLogin(ctx, "short", tc.encoded)
			if err != nil || result.Valid != tc.valid || strings.Join(order, ",") != "scrypt,bcrypt" {
				t.Fatalf("VerifyForLogin() = %+v, %v, calls %v", result, err, order)
			}
			upgraded := tc.encoded == nodeBcrypt && tc.valid
			if (result.UpgradedHash != "") != upgraded {
				t.Fatalf("VerifyForLogin() upgrade = %q, expected candidate %v", result.UpgradedHash, upgraded)
			}
		})
	}
}

func TestLoginPropagatesKDFFailures(t *testing.T) {
	h := NewHasher(WriteModeLegacy)
	unavailable := errors.New("KDF unavailable")
	h.scryptKey = func([]byte, []byte, int, int, int, int) ([]byte, error) {
		return nil, unavailable
	}
	h.bcryptCompare = func([]byte, []byte) error {
		t.Fatal("bcrypt ran after scrypt failed")
		return nil
	}
	if result, err := h.VerifyForLogin(t.Context(), "short", ""); result.Valid || !errors.Is(err, unavailable) {
		t.Fatalf("VerifyForLogin() = %+v, %v", result, err)
	}

	h.scryptKey = func([]byte, []byte, int, int, int, int) ([]byte, error) {
		return make([]byte, 32), nil
	}
	h.bcryptCompare = func([]byte, []byte) error {
		return unavailable
	}
	if result, err := h.VerifyForLogin(t.Context(), "short", ""); result.Valid || !errors.Is(err, unavailable) {
		t.Fatalf("VerifyForLogin() = %+v, %v", result, err)
	}
}

func TestParseWriteMode(t *testing.T) {
	for input, want := range map[string]WriteMode{
		"":          WriteModeLegacy,
		"legacy":    WriteModeLegacy,
		"scrypt-v1": WriteModeScryptV1,
		"scrypt":    "",
		" legacy ":  "",
		"Legacy":    "",
	} {
		got, err := ParseWriteMode(input)
		if got != want || (err == nil) != (want != "") {
			t.Errorf("ParseWriteMode(%q) = %v, %v, want %v", input, got, err, want)
		}
	}
}
