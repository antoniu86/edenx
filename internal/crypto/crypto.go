// Package crypto reads and writes .ednx files: text encrypted with
// AES-256-GCM under a key made from a password with Argon2id.
package crypto

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"io"

	"golang.org/x/crypto/argon2"
)

// File formats.
//
// Version 2 (written since eden 0.7.2):
//
//	[4]  magic "EDNX"
//	[1]  version 0x02
//	[1]  key derivation: 0x01 = Argon2id
//	[4]  Argon2 passes (little endian)
//	[4]  Argon2 memory in KiB (little endian)
//	[1]  Argon2 threads
//	[32] salt
//	[12] AES-256-GCM nonce
//	[N]  ciphertext + 16-byte tag
//
// The whole header (everything before the ciphertext) is authenticated as
// GCM additional data, so changing any of it makes the file refuse to open.
//
// Version 1 (eden 0.6–0.7.1, still read): magic, version 0x01, salt, nonce,
// ciphertext; Argon2id with 3 passes, 64 MiB, 4 threads; header not
// authenticated. Files are written as version 2 when saved again.
const (
	Magic     = "EDNX"
	SaltSize  = 32
	NonceSize = 12

	versionV1 = byte(0x01)
	versionV2 = byte(0x02)
	kdfArgon2 = byte(0x01)

	headerV1 = 4 + 1 + SaltSize + NonceSize                 // 49
	headerV2 = 4 + 1 + 1 + 4 + 4 + 1 + SaltSize + NonceSize // 59
	// HeaderSize is the smallest header of any version.
	HeaderSize = headerV1
)

// Params are the Argon2id settings used to turn a password into a key.
type Params struct {
	Time    uint32 // passes over memory
	Memory  uint32 // KiB
	Threads uint8
}

// DefaultParams are used for new files.
var DefaultParams = Params{Time: 3, Memory: 64 * 1024, Threads: 4}

// Limits on settings read from a file, so a crafted file can't make eden
// use gigabytes of memory or minutes of work just by being opened.
const (
	maxTime   = 20
	maxMemory = 1024 * 1024 // 1 GiB, in KiB
)

var (
	ErrInvalidMagic   = errors.New("not an .ednx encrypted file")
	ErrInvalidVersion = errors.New("unsupported .ednx format version")
	ErrBadParams      = errors.New(".ednx file asks for unsafe key settings")
	ErrDecryptFailed  = errors.New("decryption failed: wrong password or corrupted file")
)

// IsEncrypted checks if data starts with the EDNX magic header.
func IsEncrypted(data []byte) bool {
	return len(data) >= 4 && string(data[:4]) == Magic
}

// Version returns the format version of an .ednx file, or 0.
func Version(data []byte) int {
	if !IsEncrypted(data) || len(data) < 5 {
		return 0
	}
	return int(data[4])
}

// Wipe overwrites b with zeros. Use it on passwords and keys once done.
func Wipe(b []byte) {
	for i := range b {
		b[i] = 0
	}
}

// Encrypt encrypts plaintext with password and returns a version 2 .ednx file.
func Encrypt(plaintext, password []byte) ([]byte, error) {
	return encryptV2(plaintext, password, DefaultParams)
}

func encryptV2(plaintext, password []byte, p Params) ([]byte, error) {
	header := make([]byte, headerV2)
	copy(header, Magic)
	header[4] = versionV2
	header[5] = kdfArgon2
	binary.LittleEndian.PutUint32(header[6:], p.Time)
	binary.LittleEndian.PutUint32(header[10:], p.Memory)
	header[14] = p.Threads
	salt := header[15 : 15+SaltSize]
	nonce := header[15+SaltSize:]
	if _, err := io.ReadFull(rand.Reader, salt); err != nil {
		return nil, fmt.Errorf("failed to generate salt: %w", err)
	}
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return nil, fmt.Errorf("failed to generate nonce: %w", err)
	}
	gcm, err := newGCM(password, salt, p)
	if err != nil {
		return nil, err
	}
	return gcm.Seal(header, nonce, plaintext, header), nil
}

// Decrypt opens an .ednx file of any supported version with password.
func Decrypt(data, password []byte) ([]byte, error) {
	if !IsEncrypted(data) || len(data) < 5 {
		return nil, ErrInvalidMagic
	}
	switch data[4] {
	case versionV1:
		return decryptV1(data, password)
	case versionV2:
		return decryptV2(data, password)
	}
	return nil, ErrInvalidVersion
}

func decryptV2(data, password []byte) ([]byte, error) {
	if len(data) < headerV2 {
		return nil, ErrDecryptFailed
	}
	if data[5] != kdfArgon2 {
		return nil, ErrInvalidVersion
	}
	p := Params{
		Time:    binary.LittleEndian.Uint32(data[6:]),
		Memory:  binary.LittleEndian.Uint32(data[10:]),
		Threads: data[14],
	}
	if p.Time < 1 || p.Time > maxTime || p.Memory < 8*1024 || p.Memory > maxMemory || p.Threads < 1 {
		return nil, ErrBadParams
	}
	header := data[:headerV2]
	salt := header[15 : 15+SaltSize]
	nonce := header[15+SaltSize:]
	gcm, err := newGCM(password, salt, p)
	if err != nil {
		return nil, err
	}
	plain, err := gcm.Open(nil, nonce, data[headerV2:], header)
	if err != nil {
		return nil, ErrDecryptFailed
	}
	return plain, nil
}

func decryptV1(data, password []byte) ([]byte, error) {
	if len(data) < headerV1 {
		return nil, ErrInvalidMagic
	}
	salt := data[5 : 5+SaltSize]
	nonce := data[5+SaltSize : headerV1]
	gcm, err := newGCM(password, salt, DefaultParams)
	if err != nil {
		return nil, err
	}
	plain, err := gcm.Open(nil, nonce, data[headerV1:], nil)
	if err != nil {
		return nil, ErrDecryptFailed
	}
	return plain, nil
}

// newGCM derives the key and returns the cipher; the key itself is wiped.
func newGCM(password, salt []byte, p Params) (cipher.AEAD, error) {
	key := argon2.IDKey(password, salt, p.Time, p.Memory, p.Threads, 32)
	defer Wipe(key)
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("failed to create cipher: %w", err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("failed to create GCM: %w", err)
	}
	return gcm, nil
}
