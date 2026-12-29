package httpapi

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"log/slog"
	"os"
	"path"
	"path/filepath"
	"strings"
)

func safeAttachmentFileName(name string) (string, error) {
	name = strings.TrimSpace(strings.ReplaceAll(name, "\\", "/"))
	name = path.Base(name)
	name = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return -1
		}
		return r
	}, name)
	name = strings.TrimSpace(name)
	if name == "" || name == "." || name == ".." || name == "/" {
		return "", errors.New("File name is required")
	}
	if len(name) > 255 {
		return "", errors.New("File name must not exceed 255 bytes")
	}
	return name, nil
}

func blobStoragePath(root, hashHex string) string {
	if len(hashHex) != sha256.Size*2 {
		return ""
	}
	if _, err := hex.DecodeString(hashHex); err != nil {
		return ""
	}
	return filepath.Join(root, hashHex[:2], hashHex)
}

// installBlobFile atomically publishes a synced temporary file under its
// content-addressed destination. An existing file is reused only when its
// size and SHA-256 match; a mismatched file is replaced.
func installBlobFile(tempPath, destination, expectedHash string, expectedSize int64) (bool, error) {
	if err := os.Link(tempPath, destination); err == nil {
		return true, nil
	}
	matches, exists, err := existingBlobMatches(destination, expectedHash, expectedSize)
	if err != nil {
		return false, err
	}
	if exists && matches {
		return false, nil
	}
	if err := os.Rename(tempPath, destination); err != nil {
		return false, err
	}
	if exists {
		slog.Warn("replaced blob file whose content did not match its hash", "sha256", expectedHash)
		return false, nil
	}
	return true, nil
}

func existingBlobMatches(destination, expectedHash string, expectedSize int64) (matches, exists bool, err error) {
	info, err := os.Stat(destination)
	if errors.Is(err, os.ErrNotExist) {
		return false, false, nil
	}
	if err != nil {
		return false, false, err
	}
	if info.IsDir() {
		return false, true, errors.New("blob destination is a directory")
	}
	if info.Size() != expectedSize {
		return false, true, nil
	}
	file, err := os.Open(destination)
	if err != nil {
		return false, true, err
	}
	defer file.Close()
	hash := sha256.New()
	if _, err := io.Copy(hash, file); err != nil {
		return false, true, err
	}
	return hex.EncodeToString(hash.Sum(nil)) == expectedHash, true, nil
}
