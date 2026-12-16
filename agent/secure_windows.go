package main

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// knownFolder returns a system folder from Windows itself. The program runs with administrator rights, and the environment
// variables it could use instead (ProgramFiles, ProgramData, TEMP) are set by whoever started it: a program running as the same
// user can change them for a program it starts with "Run as administrator".
func knownFolder(id *windows.KNOWNFOLDERID, fallback string) string {
	if p, err := windows.KnownFolderPath(id, windows.KF_FLAG_DEFAULT); err == nil && p != "" {
		return p
	}
	return fallback
}

// systemTool is the full path of a Windows program in the System32 folder, so a look-alike earlier in the PATH is never run with
// elevated rights. Anything that isn't there (or has a path already) is returned unchanged.
func systemTool(name string) string {
	if strings.ContainsAny(name, `\/`) {
		return name
	}
	dir, err := windows.GetSystemDirectory()
	if err != nil {
		return name
	}
	candidates := []string{filepath.Join(dir, name), filepath.Join(dir, name+".exe")}
	if name == "powershell.exe" {
		candidates = []string{filepath.Join(dir, "WindowsPowerShell", "v1.0", "powershell.exe")}
	}
	for _, c := range candidates {
		if st, err := os.Stat(c); err == nil && !st.IsDir() {
			return c
		}
	}
	return name
}

// isReparsePoint is true for a junction or a symbolic link: a folder that is really somewhere else.
func isReparsePoint(fi os.FileInfo) bool {
	if fi.Mode()&(os.ModeSymlink|os.ModeIrregular) != 0 {
		return true
	}
	if d, ok := fi.Sys().(*syscall.Win32FileAttributeData); ok {
		return d.FileAttributes&syscall.FILE_ATTRIBUTE_REPARSE_POINT != 0
	}
	return false
}

// trustedOwner says whether SYSTEM or the Administrators group owns the file or folder. The owner of an object can always change
// who may access it, so a folder that an ordinary user created is theirs for ever, whatever its permissions say now.
func trustedOwner(path string) bool {
	sd, err := windows.GetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION)
	if err != nil {
		return false
	}
	owner, _, err := sd.Owner()
	if err != nil || owner == nil {
		return false
	}
	return owner.IsWellKnown(windows.WinLocalSystemSid) || owner.IsWellKnown(windows.WinBuiltinAdministratorsSid)
}

// protectedDescriptor is "full control for SYSTEM and Administrators, nothing inherited, nobody else".
const protectedDescriptor = "D:PAI(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)"

// ensureSecureDir makes sure [dir] exists and only SYSTEM and Administrators can touch it, which matters because it holds the token
// and the private key: whoever can write there can make the service run commands as SYSTEM.
//
// A folder that already exists is only trusted if it is a real folder owned by SYSTEM or Administrators. Otherwise (an ordinary
// user made it before the installer did, or made it a junction to somewhere else) it is deleted and made again, together with
// whatever was put in it: a token or certificate planted there must never be used.
func ensureSecureDir(dir string) error {
	if fi, err := os.Lstat(dir); err == nil {
		if fi.IsDir() && !isReparsePoint(fi) && trustedOwner(dir) {
			return lockDown(dir)
		}
		log.Printf("the folder %s is not owned by SYSTEM or Administrators (or is a link): replacing it", dir)
		if err := removeUntrusted(dir, fi); err != nil {
			return fmt.Errorf("%s was not made by this program and could not be replaced: %w", dir, err)
		}
	}
	return createProtectedDir(dir)
}

func createProtectedDir(dir string) error {
	if err := os.MkdirAll(filepath.Dir(dir), 0o755); err != nil {
		return err
	}
	sd, err := windows.SecurityDescriptorFromString(protectedDescriptor)
	if err != nil {
		return err
	}
	sa := &windows.SecurityAttributes{Length: uint32(unsafe.Sizeof(windows.SecurityAttributes{})), SecurityDescriptor: sd}
	p, err := windows.UTF16PtrFromString(dir)
	if err != nil {
		return err
	}
	// Made with its permissions in one step: there is no moment when it exists and other users can reach it.
	if err := windows.CreateDirectory(p, sa); err != nil {
		return err
	}
	if fi, err := os.Lstat(dir); err != nil || !trustedOwner(dir) || isReparsePoint(fi) {
		return fmt.Errorf("%s is not owned by SYSTEM or Administrators after it was created", dir)
	}
	return nil
}

func removeUntrusted(dir string, fi os.FileInfo) error {
	if isReparsePoint(fi) {
		return os.Remove(dir) // only the link; whatever it points to is left alone
	}
	// The administrator can take ownership of anything, then delete it.
	output("takeown", "/F", dir, "/R", "/D", "Y")
	output("icacls", dir, "/grant", "*S-1-5-32-544:(OI)(CI)F", "/T", "/C")
	if err := os.RemoveAll(dir); err != nil {
		return err
	}
	if _, err := os.Lstat(dir); err == nil {
		return fmt.Errorf("it is still there")
	}
	return nil
}
