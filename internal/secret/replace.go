package secret

import (
	"os"
	"runtime"
)

// ReplaceFile moves tmp onto dest. Windows cannot rename over an existing file.
func ReplaceFile(tmp, dest string) error {
	if err := os.Rename(tmp, dest); err == nil {
		return nil
	} else if runtime.GOOS != "windows" {
		return err
	}
	if err := os.Remove(dest); err != nil && !os.IsNotExist(err) {
		return err
	}
	return os.Rename(tmp, dest)
}
