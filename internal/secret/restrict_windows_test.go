//go:build windows

package secret

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/windows"
)

func TestRestrictRemovesWorldAccess(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "subscription.url")
	if err := os.WriteFile(path, []byte("https://example.test/sub\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := Restrict(dir); err != nil {
		t.Fatal(err)
	}
	if err := Restrict(path); err != nil {
		t.Fatal(err)
	}
	sd, err := windows.GetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		t.Fatal(err)
	}
	sddl := sd.String()
	for _, token := range []string{";WD)", ";BU)", "S-1-1-0"} {
		if strings.Contains(sddl, token) {
			t.Fatalf("secret ACL still grants world access: %s", sddl)
		}
	}
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(sddl, user.User.Sid.String()) {
		t.Fatalf("secret ACL missing current user: %s", sddl)
	}
	if !strings.Contains(sddl, ";SY)") && !strings.Contains(sddl, "S-1-5-18") {
		t.Fatalf("secret ACL missing SYSTEM: %s", sddl)
	}
}
