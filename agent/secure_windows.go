package main

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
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

// windowsTool is the full path of a program in the Windows folder itself (explorer.exe lives there, not in System32).
func windowsTool(name string) string {
	if dir, err := windows.GetWindowsDirectory(); err == nil {
		if p := filepath.Join(dir, name); fileExists(p) {
			return p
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

// trustedOwner says whether the file or folder is owned by SYSTEM, the Administrators group, or an account that is itself an
// administrator. The owner of an object can always change who may access it, so a folder that an ordinary user created is theirs for
// ever, whatever its permissions say now. (An administrator who took ownership with `takeown` is the owner but is still trusted.)
func trustedOwner(path string) bool {
	sd, err := windows.GetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION)
	if err != nil {
		return false
	}
	owner, _, err := sd.Owner()
	if err != nil || owner == nil {
		return false
	}
	return owner.IsWellKnown(windows.WinLocalSystemSid) || owner.IsWellKnown(windows.WinBuiltinAdministratorsSid) || isAdministratorAccount(owner)
}

var (
	netapi32                  = windows.NewLazySystemDLL("netapi32.dll")
	procNetUserGetLocalGroups = netapi32.NewProc("NetUserGetLocalGroups")
	procNetApiBufferFree      = netapi32.NewProc("NetApiBufferFree")
)

// isAdministratorAccount says whether [sid] is a user account that belongs to the local Administrators group (directly or through
// another group). If it cannot be worked out, it is not trusted.
func isAdministratorAccount(sid *windows.SID) bool {
	account, domain, kind, err := sid.LookupAccount("")
	if err != nil || kind != windows.SidTypeUser {
		return false
	}
	adminSID, err := windows.StringToSid("S-1-5-32-544")
	if err != nil {
		return false
	}
	adminName, _, _, err := adminSID.LookupAccount("") // the group's name in this PC's language
	if err != nil {
		return false
	}
	user := account
	if domain != "" {
		user = domain + `\` + account
	}
	name, err := windows.UTF16PtrFromString(user)
	if err != nil {
		return false
	}
	var buf *byte
	var read, total uint32
	const includeIndirect = 1 // LG_INCLUDE_INDIRECT
	r, _, _ := procNetUserGetLocalGroups.Call(0, uintptr(unsafe.Pointer(name)), 0, includeIndirect,
		uintptr(unsafe.Pointer(&buf)), 0xFFFFFFFF, uintptr(unsafe.Pointer(&read)), uintptr(unsafe.Pointer(&total)))
	if r != 0 || buf == nil {
		return false
	}
	defer procNetApiBufferFree.Call(uintptr(unsafe.Pointer(buf)))
	for _, group := range unsafe.Slice((**uint16)(unsafe.Pointer(buf)), read) {
		if strings.EqualFold(windows.UTF16PtrToString(group), adminName) {
			return true
		}
	}
	return false
}

// protectedDescriptor is "full control for SYSTEM and Administrators, nothing inherited, nobody else".
const protectedDescriptor = "D:PAI(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)"

func protectedAttributes() (*windows.SecurityAttributes, *windows.SECURITY_DESCRIPTOR, error) {
	sd, err := windows.SecurityDescriptorFromString(protectedDescriptor)
	if err != nil {
		return nil, nil, err
	}
	return &windows.SecurityAttributes{Length: uint32(unsafe.Sizeof(windows.SecurityAttributes{})), SecurityDescriptor: sd}, sd, nil
}

// resetPermissions replaces the folder's whole permission list (not just adds to it) with "SYSTEM and Administrators only", so no
// other entry that might be there survives.
func resetPermissions(dir string) error {
	_, sd, err := protectedAttributes()
	if err != nil {
		return err
	}
	dacl, _, err := sd.DACL()
	if err != nil {
		return err
	}
	return windows.SetNamedSecurityInfo(dir, windows.SE_FILE_OBJECT,
		windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION, nil, nil, dacl, nil)
}

// ensureSecureDir makes sure [dir] exists and only SYSTEM and Administrators can touch it, which matters because it holds the token
// and the private key: whoever can write there can make the service run commands as SYSTEM.
//
// A folder that already exists is only trusted if it is a real folder owned by SYSTEM or an administrator. Otherwise (an ordinary
// user made it before the installer did, or made it a link to somewhere else) it is moved out of the way, a fresh one is made, and
// the old one is deleted if possible: a token or certificate planted there must never be used. Moving, not changing anything in
// it, means nothing the attacker controls (links inside it, say) is followed or modified.
func ensureSecureDir(dir string) error {
	removeLeftovers(dir)
	if fi, err := os.Lstat(dir); err == nil {
		if fi.IsDir() && !isReparsePoint(fi) && trustedOwner(dir) {
			if err := resetPermissions(dir); err != nil {
				return err
			}
			return dropUntrustedFiles(dir)
		}
		log.Printf("the folder %s is not owned by an administrator (or is a link): replacing it", dir)
		aside := fmt.Sprintf("%s.old-%d", dir, time.Now().UnixNano())
		if err := os.Rename(dir, aside); err != nil {
			return fmt.Errorf("%s was not made by this program and could not be moved away: %w", dir, err)
		}
		removeLeftovers(dir)
	}
	return createProtectedDir(dir)
}

func createProtectedDir(dir string) error {
	if err := os.MkdirAll(filepath.Dir(dir), 0o755); err != nil {
		return err
	}
	sa, _, err := protectedAttributes()
	if err != nil {
		return err
	}
	p, err := windows.UTF16PtrFromString(dir)
	if err != nil {
		return err
	}
	// Made with its permissions in one step: there is no moment when it exists and other users can reach it.
	if err := windows.CreateDirectory(p, sa); err != nil {
		return err
	}
	if fi, err := os.Lstat(dir); err != nil || !trustedOwner(dir) || isReparsePoint(fi) {
		return fmt.Errorf("%s is not owned by an administrator after it was created", dir)
	}
	return nil
}

// dropUntrustedFiles deletes anything in the folder that an ordinary user owns or that is a link: the folder itself is fine, but a
// file in it (a token or key) from before it was locked down must not be believed.
func dropUntrustedFiles(dir string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, e := range entries {
		path := filepath.Join(dir, e.Name())
		fi, err := os.Lstat(path)
		if err != nil {
			continue
		}
		if isReparsePoint(fi) || !trustedOwner(path) {
			log.Printf("removing %s: it is a link or not owned by an administrator", path)
			if isReparsePoint(fi) || !fi.IsDir() {
				os.Remove(path)
			} else {
				os.RemoveAll(path)
			}
			if _, err := os.Lstat(path); err == nil {
				return fmt.Errorf("%s is not trustworthy and could not be removed", path)
			}
		}
	}
	return nil
}

// removeLeftovers deletes the folders that earlier calls moved aside, as far as it can (a link is removed as a link, never followed).
func removeLeftovers(dir string) {
	old, _ := filepath.Glob(dir + ".old-*")
	for _, p := range old {
		if fi, err := os.Lstat(p); err == nil {
			if isReparsePoint(fi) {
				os.Remove(p)
			} else {
				os.RemoveAll(p)
			}
		}
	}
}

// safeModules starts every PowerShell script this program runs with elevated rights: PowerShell loads its cmdlets from the folders in
// PSModulePath, which begins with one in the user's own profile, so a program of the same user could put a look-alike there. This
// limits the search to the folders that belong to Windows.
const safeModules = `$env:PSModulePath = "$PSHOME\Modules;$env:windir\System32\WindowsPowerShell\v1.0\Modules"; `
