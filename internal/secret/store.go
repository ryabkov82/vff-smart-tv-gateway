package secret

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

var hwidRE = regexp.MustCompile(`^[a-zA-Z0-9=-]{10,64}$`)

func WriteFile(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	if err := Restrict(dir); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	if err := Restrict(tmp); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := ReplaceFile(tmp, path); err != nil {
		return err
	}
	return Restrict(path)
}

func ReadFile(path string) ([]byte, error) {
	return os.ReadFile(path)
}

func HWIDPath(secretDir string) string { return filepath.Join(secretDir, "hwid") }
func URLPath(secretDir string) string  { return filepath.Join(secretDir, "subscription.url") }
func CachePath(secretDir string) string {
	return filepath.Join(secretDir, "subscription.json")
}

func LoadOrCreateHWID(secretDir string) (string, error) {
	path := HWIDPath(secretDir)
	if b, err := os.ReadFile(path); err == nil {
		id := strings.TrimSpace(string(b))
		if hwidRE.MatchString(id) {
			return id, nil
		}
	}
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	id := hex.EncodeToString(buf)
	if err := WriteFile(path, []byte(id+"\n")); err != nil {
		return "", err
	}
	return id, nil
}

func RandomToken(n int) (string, error) {
	buf := make([]byte, n)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}

func Redact(s string) string {
	if s == "" {
		return ""
	}
	return "<redacted>"
}

func ValidateHWID(id string) error {
	if !hwidRE.MatchString(id) {
		return fmt.Errorf("hwid format rejected")
	}
	return nil
}
