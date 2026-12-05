package syncbackup

import (
	"archive/zip"
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"io"
	"path"
	"sort"
	"strings"
)

const (
	archiveMagic           = "MSBK01"
	saltSize               = 16
	nonceSize              = 12
	pbkdf2Iterations       = 200_000
	maxArchiveEntries      = 16384
	maxArchiveExtractBytes = 256 << 20
	maxArchiveBlobBytes    = 288 << 20
)

var (
	ErrEmptyPassphrase   = errors.New("backup passphrase is required")
	ErrInvalidArchive    = errors.New("invalid or corrupt backup archive")
	ErrWrongPassphrase   = errors.New("wrong passphrase or tampered backup")
	ErrUnsafeArchivePath = errors.New("unsafe archive member path")
)

// BuildEncryptedArchive packs files deterministically into a ZIP container and encrypts it
// using AES-256-GCM with a key derived via PBKDF2-HMAC-SHA256.
func BuildEncryptedArchive(passphrase string, files map[string][]byte) ([]byte, error) {
	if passphrase == "" {
		return nil, ErrEmptyPassphrase
	}
	names := make([]string, 0, len(files))
	for name := range files {
		if !validArchiveName(name) {
			return nil, ErrUnsafeArchivePath
		}
		names = append(names, name)
	}
	sort.Strings(names)

	var zipBuf bytes.Buffer
	zw := zip.NewWriter(&zipBuf)
	for _, name := range names {
		header := &zip.FileHeader{
			Name:   name,
			Method: zip.Deflate,
		}
		w, err := zw.CreateHeader(header)
		if err != nil {
			_ = zw.Close()
			return nil, err
		}
		if _, err := w.Write(files[name]); err != nil {
			_ = zw.Close()
			return nil, err
		}
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	plain := zipBuf.Bytes()
	if len(plain) > maxArchiveExtractBytes {
		return nil, ErrInvalidArchive
	}

	salt := make([]byte, saltSize)
	if _, err := io.ReadFull(rand.Reader, salt); err != nil {
		return nil, err
	}
	key, err := pbkdf2.Key(sha256.New, passphrase, salt, pbkdf2Iterations, 32)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, nonceSize)
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return nil, err
	}

	out := make([]byte, 0, len(archiveMagic)+saltSize+nonceSize+len(plain)+gcm.Overhead())
	out = append(out, archiveMagic...)
	out = append(out, salt...)
	out = append(out, nonce...)
	ciphertext := gcm.Seal(nil, nonce, plain, []byte(archiveMagic))
	out = append(out, ciphertext...)
	return out, nil
}

// ExtractEncryptedArchive verifies and decrypts an MSBK01 archive and returns its files
// after enforcing zip-slip, symlink, entry-count, and uncompressed byte limits.
func ExtractEncryptedArchive(passphrase string, blob []byte) (map[string][]byte, error) {
	if passphrase == "" {
		return nil, ErrEmptyPassphrase
	}
	headerLen := len(archiveMagic) + saltSize + nonceSize
	if len(blob) <= headerLen || len(blob) > maxArchiveBlobBytes || string(blob[:len(archiveMagic)]) != archiveMagic {
		return nil, ErrInvalidArchive
	}
	salt := blob[len(archiveMagic) : len(archiveMagic)+saltSize]
	nonce := blob[len(archiveMagic)+saltSize : headerLen]
	ciphertext := blob[headerLen:]

	key, err := pbkdf2.Key(sha256.New, passphrase, salt, pbkdf2Iterations, 32)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	plain, err := gcm.Open(nil, nonce, ciphertext, []byte(archiveMagic))
	if err != nil {
		return nil, ErrWrongPassphrase
	}

	zr, err := zip.NewReader(bytes.NewReader(plain), int64(len(plain)))
	if err != nil {
		return nil, ErrInvalidArchive
	}
	if len(zr.File) > maxArchiveEntries {
		return nil, ErrInvalidArchive
	}
	files := make(map[string][]byte, len(zr.File))
	var totalBytes int64
	for _, member := range zr.File {
		if !validArchiveName(member.Name) || member.Mode()&^0777 != 0 && !member.Mode().IsRegular() {
			return nil, ErrUnsafeArchivePath
		}
		if member.FileInfo().IsDir() {
			continue
		}
		rc, err := member.Open()
		if err != nil {
			return nil, ErrInvalidArchive
		}
		remaining := maxArchiveExtractBytes - totalBytes
		if remaining < 0 {
			_ = rc.Close()
			return nil, ErrInvalidArchive
		}
		data, readErr := io.ReadAll(io.LimitReader(rc, remaining+1))
		closeErr := rc.Close()
		if readErr != nil || closeErr != nil {
			return nil, ErrInvalidArchive
		}
		totalBytes += int64(len(data))
		if totalBytes > maxArchiveExtractBytes {
			return nil, ErrInvalidArchive
		}
		files[member.Name] = data
	}
	return files, nil
}

func validArchiveName(name string) bool {
	if name == "" || strings.HasPrefix(name, "/") || strings.ContainsAny(name, "\\:\x00\r\n") {
		return false
	}
	cleaned := path.Clean(name)
	if cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, "../") || cleaned != name {
		return false
	}
	for part := range strings.SplitSeq(cleaned, "/") {
		if part == "" || part == "." || part == ".." {
			return false
		}
	}
	return true
}
