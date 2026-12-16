package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/windows"
)

func TestEnsureSecureDirMakesAProtectedFolder(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "FullControl")
	if err := ensureSecureDir(dir); err != nil {
		t.Fatal(err)
	}
	if !trustedOwner(dir) {
		t.Error("the new folder is not owned by SYSTEM or Administrators")
	}
	out, err := output("icacls", dir)
	if err != nil {
		t.Fatal(err, out)
	}
	for _, who := range []string{"BUILTIN\\Users", "Everyone", "Authenticated Users"} {
		if strings.Contains(out, who) {
			t.Errorf("%s has access:\n%s", who, out)
		}
	}
	if !strings.Contains(out, "SYSTEM") || !strings.Contains(out, "Administrators") {
		t.Errorf("SYSTEM and Administrators should have access:\n%s", out)
	}
	// a second call keeps what is in it (an update must not lose the token)
	if err := os.WriteFile(filepath.Join(dir, "token.txt"), []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := ensureSecureDir(dir); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "token.txt")); err != nil {
		t.Error("a folder that is fine was emptied")
	}
}

func TestEnsureSecureDirReplacesAFolderSomeoneElseOwns(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "FullControl")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	planted := filepath.Join(dir, "token.txt")
	if err := os.WriteFile(planted, []byte(strings.Repeat("a", 64)), 0o600); err != nil {
		t.Fatal(err)
	}
	if out, err := output("icacls", dir, "/setowner", "NT AUTHORITY\\LOCAL SERVICE"); err != nil || trustedOwner(dir) {
		t.Skipf("could not make a folder with another owner here: %v %s", err, out)
	}
	if err := ensureSecureDir(dir); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(planted); err == nil {
		t.Error("the planted token file was kept")
	}
	if !trustedOwner(dir) {
		t.Error("the replacement folder is not owned by SYSTEM or Administrators")
	}
}

func TestEnsureSecureDirDoesNotFollowAJunction(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "elsewhere")
	if err := os.Mkdir(target, 0o755); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(target, "marker.txt")
	os.WriteFile(marker, []byte("x"), 0o644)
	link := filepath.Join(root, "FullControl")
	if out, err := output("cmd.exe", "/c", "mklink", "/J", link, target); err != nil {
		t.Skipf("no junctions here: %v %s", err, out)
	}
	if err := ensureSecureDir(link); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(marker); err != nil {
		t.Error("what the link pointed to was deleted")
	}
	fi, err := os.Lstat(link)
	if err != nil || !fi.IsDir() || isReparsePoint(fi) {
		t.Errorf("the link was not replaced by a real folder: %v", err)
	}
	if !trustedOwner(link) {
		t.Error("the new folder is not owned by SYSTEM or Administrators")
	}
}

func TestSystemFoldersComeFromWindowsAndToolsFromSystem32(t *testing.T) {
	t.Setenv("ProgramData", `C:\evil`)
	t.Setenv("ProgramFiles", `C:\evil`)
	if strings.Contains(strings.ToLower(serviceConfigDir()), "evil") || strings.Contains(strings.ToLower(installDir()), "evil") {
		t.Errorf("paths follow the environment: %s, %s", serviceConfigDir(), installDir())
	}
	if p := systemTool("icacls"); !strings.Contains(strings.ToLower(p), `\system32\icacls.exe`) {
		t.Errorf("icacls resolves to %s", p)
	}
	if p := systemTool("powershell.exe"); !strings.Contains(strings.ToLower(p), `\windowspowershell\v1.0\powershell.exe`) {
		t.Errorf("powershell resolves to %s", p)
	}
	if _, err := windows.GetSystemDirectory(); err != nil {
		t.Fatal(err)
	}
}
