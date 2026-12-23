package core

import (
	"archive/zip"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

func BinaryName() string {
	if runtime.GOOS == "windows" {
		return "xray.exe"
	}
	return "xray"
}

func FileSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func ExpectedBinaryHash() string {
	if runtime.GOOS == "windows" {
		return WindowsExeSHA256
	}
	return LinuxBinSHA256
}

func VerifyBinary(path string) error {
	sum, err := FileSHA256(path)
	if err != nil {
		return err
	}
	if !strings.EqualFold(sum, ExpectedBinaryHash()) {
		return fmt.Errorf("xray binary hash mismatch")
	}
	return nil
}

func FindBinary(coreDir string) (string, error) {
	candidates := []string{}
	if exe, err := os.Executable(); err == nil {
		candidates = append(candidates, filepath.Join(filepath.Dir(exe), BinaryName()))
	}
	candidates = append(candidates, filepath.Join(coreDir, BinaryName()))
	for _, c := range candidates {
		if st, err := os.Stat(c); err == nil && !st.IsDir() {
			if err := VerifyBinary(c); err != nil {
				return "", err
			}
			return c, nil
		}
	}
	return "", fmt.Errorf("pinned xray binary not found")
}

func Ensure(coreDir string) (string, error) {
	if p, err := FindBinary(coreDir); err == nil {
		return p, nil
	}
	if err := Download(coreDir); err != nil {
		return "", err
	}
	return FindBinary(coreDir)
}

func Download(coreDir string) error {
	url, zipHash := LinuxZipURL, LinuxZipSHA256
	wantName := "xray"
	if runtime.GOOS == "windows" {
		url, zipHash = WindowsZipURL, WindowsZipSHA256
		wantName = "xray.exe"
	} else if runtime.GOOS != "linux" {
		return fmt.Errorf("automatic core download is implemented for windows and linux only")
	}
	if err := os.MkdirAll(coreDir, 0o700); err != nil {
		return err
	}
	client := &http.Client{Timeout: 60 * time.Second}
	resp, err := client.Get(url)
	if err != nil {
		return fmt.Errorf("core download failed")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("core download http %d", resp.StatusCode)
	}
	tmp, err := os.CreateTemp(coreDir, "xray-*.zip")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	h := sha256.New()
	if _, err := io.Copy(io.MultiWriter(tmp, h), resp.Body); err != nil {
		tmp.Close()
		return err
	}
	tmp.Close()
	if hex.EncodeToString(h.Sum(nil)) != zipHash {
		return fmt.Errorf("core zip hash mismatch")
	}
	zr, err := zip.OpenReader(tmpName)
	if err != nil {
		return err
	}
	defer zr.Close()
	var src *zip.File
	for _, f := range zr.File {
		if filepath.Base(f.Name) == wantName {
			src = f
			break
		}
	}
	if src == nil {
		return fmt.Errorf("core zip missing binary")
	}
	rc, err := src.Open()
	if err != nil {
		return err
	}
	defer rc.Close()
	dst := filepath.Join(coreDir, BinaryName())
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o700)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, rc); err != nil {
		out.Close()
		return err
	}
	out.Close()
	return VerifyBinary(dst)
}
