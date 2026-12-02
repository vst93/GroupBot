package privatefs

import (
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/windows"
)

func TestWindowsRejectsSharedTokenAndExistingSharedRoot(t *testing.T) {
	root := filepath.Join(t.TempDir(), "private")
	if err := InitRoot(root); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, "fixture.token")
	if err := os.WriteFile(path, []byte("test"), 0600); err != nil {
		t.Fatal(err)
	}
	checkFile := func() error {
		f, err := os.Open(path)
		if err != nil {
			return err
		}
		defer f.Close()
		return CheckToken(f)
	}
	if err := checkFile(); err != nil {
		t.Fatal(err)
	}
	share := func(path string) {
		t.Helper()
		sd, err := windows.SecurityDescriptorFromString("D:P(A;OICI;FA;;;WD)")
		if err != nil {
			t.Fatal(err)
		}
		acl, _, err := sd.DACL()
		if err != nil {
			t.Fatal(err)
		}
		if err = windows.SetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION, nil, nil, acl, nil); err != nil {
			t.Fatal(err)
		}
	}
	share(path)
	if checkFile() == nil {
		t.Fatal("shared token accepted")
	}
	share(root)
	if InitRoot(root) == nil {
		t.Fatal("shared existing root accepted")
	}
}
