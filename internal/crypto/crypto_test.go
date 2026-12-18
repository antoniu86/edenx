package crypto

import (
	"bytes"
	"errors"
	"testing"
)

func TestRoundTrip(t *testing.T) {
	plain := []byte("db password: river-copper-falcon-82\nșțăî 世界\n")
	enc, err := Encrypt(plain, "correct horse")
	if err != nil {
		t.Fatal(err)
	}
	if !IsEncrypted(enc) {
		t.Fatal("output lacks the EDNX header")
	}
	if bytes.Contains(enc, []byte("river-copper")) {
		t.Fatal("plaintext visible in the encrypted output")
	}
	got, err := Decrypt(enc, "correct horse")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, plain) {
		t.Fatalf("round trip changed the text: %q", got)
	}
}

func TestEncryptIsRandomised(t *testing.T) {
	a, _ := Encrypt([]byte("same"), "pw")
	b, _ := Encrypt([]byte("same"), "pw")
	if bytes.Equal(a, b) {
		t.Fatal("two encryptions of the same text are identical")
	}
}

func TestWrongPasswordAndDamage(t *testing.T) {
	enc, err := Encrypt([]byte("secret"), "pw")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Decrypt(enc, "PW"); !errors.Is(err, ErrDecryptFailed) {
		t.Fatalf("wrong password: err = %v", err)
	}

	flipped := bytes.Clone(enc)
	flipped[len(flipped)-1] ^= 1
	if _, err := Decrypt(flipped, "pw"); !errors.Is(err, ErrDecryptFailed) {
		t.Fatalf("damaged file: err = %v", err)
	}

	if _, err := Decrypt(enc[:HeaderSize-1], "pw"); err == nil {
		t.Fatal("truncated header accepted")
	}
	if _, err := Decrypt(enc[:HeaderSize+3], "pw"); err == nil {
		t.Fatal("truncated body accepted")
	}

	badVersion := bytes.Clone(enc)
	badVersion[4] = 0x7f
	if _, err := Decrypt(badVersion, "pw"); !errors.Is(err, ErrInvalidVersion) {
		t.Fatalf("unknown version: err = %v", err)
	}
}

func TestIsEncrypted(t *testing.T) {
	if IsEncrypted([]byte("EDN")) || IsEncrypted([]byte("hello world")) {
		t.Fatal("plain data reported as encrypted")
	}
}
