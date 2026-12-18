package crypto

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"io"
	"testing"

	"golang.org/x/crypto/argon2"
)

var pw = []byte("correct horse")

// encryptV1 writes the old format exactly as eden 0.6–0.7.1 did.
func encryptV1(t *testing.T, plaintext, password []byte) []byte {
	t.Helper()
	salt := make([]byte, SaltSize)
	nonce := make([]byte, NonceSize)
	io.ReadFull(rand.Reader, salt)
	io.ReadFull(rand.Reader, nonce)
	key := argon2.IDKey(password, salt, 3, 64*1024, 4, 32)
	block, _ := aes.NewCipher(key)
	gcm, _ := cipher.NewGCM(block)
	out := append([]byte(Magic), versionV1)
	out = append(out, salt...)
	out = append(out, nonce...)
	return gcm.Seal(out, nonce, plaintext, nil)
}

func TestRoundTripV2(t *testing.T) {
	plain := []byte("db password: river-copper-falcon-82\nșțăî 世界\n")
	enc, err := Encrypt(plain, pw)
	if err != nil {
		t.Fatal(err)
	}
	if !IsEncrypted(enc) || Version(enc) != 2 {
		t.Fatalf("header: encrypted=%v version=%d", IsEncrypted(enc), Version(enc))
	}
	if got := binary.LittleEndian.Uint32(enc[10:]); got != DefaultParams.Memory {
		t.Fatalf("stored memory %d, want %d", got, DefaultParams.Memory)
	}
	if bytes.Contains(enc, []byte("river-copper")) {
		t.Fatal("plaintext visible in the encrypted output")
	}
	got, err := Decrypt(enc, pw)
	if err != nil || !bytes.Equal(got, plain) {
		t.Fatalf("round trip: %q, %v", got, err)
	}
}

func TestReadsVersion1(t *testing.T) {
	old := encryptV1(t, []byte("old file"), pw)
	if Version(old) != 1 {
		t.Fatalf("version %d", Version(old))
	}
	got, err := Decrypt(old, pw)
	if err != nil || string(got) != "old file" {
		t.Fatalf("v1: %q, %v", got, err)
	}
	if _, err := Decrypt(old, []byte("wrong")); !errors.Is(err, ErrDecryptFailed) {
		t.Fatalf("v1 wrong password: %v", err)
	}
}

func TestEncryptIsRandomised(t *testing.T) {
	a, _ := Encrypt([]byte("same"), pw)
	b, _ := Encrypt([]byte("same"), pw)
	if bytes.Equal(a, b) {
		t.Fatal("two encryptions of the same text are identical")
	}
}

func TestHeaderIsAuthenticated(t *testing.T) {
	enc, _ := Encrypt([]byte("secret"), pw)
	// Lower the passes from 3 to 2: still allowed, but the header no longer
	// matches what was sealed.
	tampered := bytes.Clone(enc)
	binary.LittleEndian.PutUint32(tampered[6:], 2)
	if _, err := Decrypt(tampered, pw); !errors.Is(err, ErrDecryptFailed) {
		t.Fatalf("changed header accepted: %v", err)
	}
	salt := bytes.Clone(enc)
	salt[20] ^= 1
	if _, err := Decrypt(salt, pw); !errors.Is(err, ErrDecryptFailed) {
		t.Fatalf("changed salt accepted: %v", err)
	}
}

func TestRefusesUnsafeParams(t *testing.T) {
	enc, _ := Encrypt([]byte("secret"), pw)
	huge := bytes.Clone(enc)
	binary.LittleEndian.PutUint32(huge[10:], 4*1024*1024) // 4 GiB
	if _, err := Decrypt(huge, pw); !errors.Is(err, ErrBadParams) {
		t.Fatalf("4 GiB memory: %v", err)
	}
	slow := bytes.Clone(enc)
	binary.LittleEndian.PutUint32(slow[6:], 1000)
	if _, err := Decrypt(slow, pw); !errors.Is(err, ErrBadParams) {
		t.Fatalf("1000 passes: %v", err)
	}
}

func TestWrongPasswordAndDamage(t *testing.T) {
	enc, err := Encrypt([]byte("secret"), pw)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Decrypt(enc, []byte("Correct horse")); !errors.Is(err, ErrDecryptFailed) {
		t.Fatalf("wrong password: err = %v", err)
	}
	flipped := bytes.Clone(enc)
	flipped[len(flipped)-1] ^= 1
	if _, err := Decrypt(flipped, pw); !errors.Is(err, ErrDecryptFailed) {
		t.Fatalf("damaged file: err = %v", err)
	}
	for _, n := range []int{3, 4, headerV2 - 1, headerV2 + 3} {
		if _, err := Decrypt(enc[:n], pw); err == nil {
			t.Fatalf("file cut to %d bytes accepted", n)
		}
	}
	badVersion := bytes.Clone(enc)
	badVersion[4] = 0x7f
	if _, err := Decrypt(badVersion, pw); !errors.Is(err, ErrInvalidVersion) {
		t.Fatalf("unknown version: err = %v", err)
	}
}

func TestWipe(t *testing.T) {
	b := []byte("secret")
	Wipe(b)
	if !bytes.Equal(b, make([]byte, 6)) {
		t.Fatalf("not wiped: %q", b)
	}
}

func TestIsEncrypted(t *testing.T) {
	if IsEncrypted([]byte("EDN")) || IsEncrypted([]byte("hello world")) {
		t.Fatal("plain data reported as encrypted")
	}
}
