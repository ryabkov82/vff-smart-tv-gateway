package secret

// Restrict applies owner-only access to a file or directory.
func Restrict(path string) error {
	return restrict(path)
}
