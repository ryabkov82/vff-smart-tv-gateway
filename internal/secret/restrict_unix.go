//go:build !windows

package secret

import "os"

func restrict(path string) error {
	st, err := os.Stat(path)
	if err != nil {
		return err
	}
	mode := os.FileMode(0o600)
	if st.IsDir() {
		mode = 0o700
	}
	return os.Chmod(path, mode)
}
