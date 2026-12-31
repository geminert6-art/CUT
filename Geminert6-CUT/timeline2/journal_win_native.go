//go:build windows && (amd64 || arm64) && go1.25

package timeline2

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"unicode/utf8"
	"unsafe"
)

var wNT = syscall.NewLazyDLL("ntdll.dll")
var wCreate = wNT.NewProc("NtCreateFile")
var wRename = wNT.NewProc("NtSetInformationFile")
var wErr = wNT.NewProc("RtlNtStatusToDosError")
var wK32 = syscall.NewLazyDLL("kernel32.dll")
var wDrive = wK32.NewProc("GetDriveTypeW")
var wFinal = wK32.NewProc("GetFinalPathNameByHandleW")
var wVolume = wK32.NewProc("GetVolumeInformationByHandleW")

const (
	wSync            = 0x00100000
	wDelete          = 0x00010000
	wGenericRead     = 0x00120089
	wGenericWrite    = 0x00120116
	wAttr            = 0x80
	wTraverse        = 0x20
	wAddFile         = 0x2
	wAddDir          = 0x4
	wShare           = 7
	wOpen            = 1
	wCreateNew       = 2
	wDirOpt          = 1
	wWriteThrough    = 2
	wSyncOpt         = 0x20
	wFileOpt         = 0x40
	wNoReparse       = 0x00200000
	wCaseInsensitive = 0x40
	wDirUse          = wGenericRead | wTraverse | wAddFile | wAddDir
)

type wUnicode struct {
	Length, MaximumLength uint16
	Buffer                *uint16
}
type wObject struct {
	Length     uint32
	Root       syscall.Handle
	Name       *wUnicode
	Attributes uint32
	Descriptor uintptr
	QoS        uintptr
}
type wIO struct{ Status, Information uintptr }
type wName struct {
	ReplaceIfExists byte
	Directory       syscall.Handle
	Length          uint32
	Name            [260]uint16
}

func wNTError(st uintptr) error {
	if uint32(st) == 0 {
		return nil
	}
	n, _, _ := wErr.Call(uintptr(uint32(st)))
	if n == 0 {
		return fmt.Errorf("unexpected NT status %#x", uint32(st))
	}
	return syscall.Errno(n)
}
func wLeaf(s string) bool {
	return utf8.ValidString(s) && s != "" && s != "." && s != ".." && filepath.IsLocal(s) && !strings.ContainsAny(s, "\\/<>:\"|?*") && !strings.HasSuffix(s, ".") && !strings.HasSuffix(s, " ") && strings.IndexFunc(s, func(r rune) bool { return r < 32 }) < 0
}
func wOpenRelative(parent *os.File, leaf string, access, share, disposition uint32, dir bool, descriptor uintptr) (*os.File, error) {
	if parent == nil || !wLeaf(leaf) {
		return nil, bad("invalid Windows journal leaf")
	}
	wide, e := syscall.UTF16FromString(leaf)
	if e != nil || len(wide) < 2 || len(wide) > 256 {
		return nil, bad("Windows journal leaf bound")
	}
	name := wUnicode{Length: uint16((len(wide) - 1) * 2), MaximumLength: uint16(len(wide) * 2), Buffer: &wide[0]}
	oa := wObject{Root: syscall.Handle(parent.Fd()), Name: &name, Attributes: wCaseInsensitive, Descriptor: descriptor}
	oa.Length = uint32(unsafe.Sizeof(oa))
	opt := uint32(wNoReparse | wSyncOpt)
	if dir {
		opt |= wDirOpt
	} else {
		opt |= wFileOpt
		if disposition == wCreateNew {
			opt |= wWriteThrough
		}
	}
	var h syscall.Handle
	var ios wIO
	st, _, _ := wCreate.Call(uintptr(unsafe.Pointer(&h)), uintptr(access|wSync), uintptr(unsafe.Pointer(&oa)), uintptr(unsafe.Pointer(&ios)), 0, syscall.FILE_ATTRIBUTE_NORMAL, uintptr(share), uintptr(disposition), uintptr(opt), 0, 0)
	runtime.KeepAlive(parent)
	runtime.KeepAlive(wide)
	runtime.KeepAlive(&oa)
	runtime.KeepAlive(&name)
	if e = wNTError(st); e != nil {
		return nil, e
	}
	f := os.NewFile(uintptr(h), leaf)
	if f == nil {
		_ = syscall.CloseHandle(h)
		return nil, os.ErrInvalid
	}
	return f, nil
}
func wMoveNoReplace(f, dir *os.File, leaf string) error {
	if f == nil || dir == nil || !commitV2.MatchString(leaf) {
		return bad("invalid commit leaf")
	}
	wide, e := syscall.UTF16FromString(leaf)
	if e != nil || len(wide) > 256 {
		return bad("Windows commit name")
	}
	info := wName{Directory: syscall.Handle(dir.Fd()), Length: uint32((len(wide) - 1) * 2)}
	copy(info.Name[:], wide)
	var ios wIO
	st, _, _ := wRename.Call(f.Fd(), uintptr(unsafe.Pointer(&ios)), uintptr(unsafe.Pointer(&info)), unsafe.Sizeof(info), 10)
	runtime.KeepAlive(&info)
	runtime.KeepAlive(f)
	runtime.KeepAlive(dir)
	return wNTError(st)
}
func wInfo(f *os.File, dir bool) (syscall.ByHandleFileInformation, error) {
	var i syscall.ByHandleFileInformation
	if f == nil {
		return i, bad("missing Windows object")
	}
	t, e := syscall.GetFileType(syscall.Handle(f.Fd()))
	if e != nil || t != syscall.FILE_TYPE_DISK {
		return i, bad("not a Windows disk object")
	}
	e = syscall.GetFileInformationByHandle(syscall.Handle(f.Fd()), &i)
	runtime.KeepAlive(f)
	if e != nil {
		return i, e
	}
	if i.FileAttributes&syscall.FILE_ATTRIBUTE_REPARSE_POINT != 0 || (i.FileAttributes&syscall.FILE_ATTRIBUTE_DIRECTORY != 0) != dir || (!dir && i.NumberOfLinks != 1) {
		return i, bad("ordinary non-reparse single-link Windows object required")
	}
	return i, nil
}
func wSame(a, b syscall.ByHandleFileInformation) bool {
	return a.VolumeSerialNumber == b.VolumeSerialNumber && a.FileIndexHigh == b.FileIndexHigh && a.FileIndexLow == b.FileIndexLow
}
func wSize(i syscall.ByHandleFileInformation) uint64 {
	return uint64(i.FileSizeHigh)<<32 | uint64(i.FileSizeLow)
}
func wRecordSame(a, b syscall.ByHandleFileInformation) bool {
	return wSame(a, b) && wSize(a) == wSize(b) && a.LastWriteTime == b.LastWriteTime && a.CreationTime == b.CreationTime
}
func wPath(raw string) (string, []string, error) {
	p := filepath.FromSlash(raw)
	v := filepath.VolumeName(p)
	if !utf8.ValidString(p) || len(v) != 2 || v[1] != ':' || !((v[0] >= 'A' && v[0] <= 'Z') || (v[0] >= 'a' && v[0] <= 'z')) || !filepath.IsAbs(p) || filepath.Clean(p) != p || len(p) < 3 || p[2] != '\\' {
		return "", nil, bad("ordinary absolute Windows drive path required")
	}
	var parts []string
	if len(p) > 3 {
		parts = strings.Split(p[3:], "\\")
	}
	for _, leaf := range parts {
		if !wLeaf(leaf) {
			return "", nil, bad("ambiguous Windows journal path")
		}
	}
	return p, parts, nil
}
func wRootVolume(f *os.File, driveRoot string) error {
	p, e := syscall.UTF16PtrFromString(driveRoot)
	if e != nil {
		return e
	}
	kind, _, _ := wDrive.Call(uintptr(unsafe.Pointer(p)))
	runtime.KeepAlive(p)
	if kind != 3 {
		return bad("V2 Windows journal requires a fixed local volume")
	}
	var name [512]uint16
	n, _, _ := wFinal.Call(f.Fd(), uintptr(unsafe.Pointer(&name[0])), uintptr(len(name)), 1)
	if n == 0 || n >= uintptr(len(name)) {
		return bad("Windows physical volume path unavailable")
	}
	normalized := syscall.UTF16ToString(name[:int(n)])
	trimmed := strings.TrimRight(normalized, "\\")
	if !strings.HasPrefix(strings.ToLower(trimmed), "\\\\?\\volume{") || trimmed != filepath.VolumeName(normalized) {
		return bad("refuse substituted or redirected Windows drive root")
	}
	var flags uint32
	var fs [32]uint16
	r, _, err := wVolume.Call(f.Fd(), 0, 0, 0, 0, uintptr(unsafe.Pointer(&flags)), uintptr(unsafe.Pointer(&fs[0])), uintptr(len(fs)))
	runtime.KeepAlive(f)
	if r == 0 {
		return err
	}
	if flags&8 == 0 || !strings.EqualFold(syscall.UTF16ToString(fs[:]), "NTFS") {
		return bad("V2 Windows journal requires local NTFS with persistent ACLs")
	}
	return nil
}
func wWalk(raw string, finalAccess uint32) (*os.File, error) {
	p, parts, e := wPath(raw)
	if e != nil {
		return nil, e
	}
	root := p[:3]
	wide, e := syscall.UTF16PtrFromString(root)
	if e != nil {
		return nil, e
	}
	acc := uint32(wAttr | wTraverse | wSync)
	if len(parts) == 0 {
		acc = finalAccess | wSync
	}
	h, e := syscall.CreateFile(wide, acc, wShare, nil, syscall.OPEN_EXISTING, syscall.FILE_FLAG_BACKUP_SEMANTICS|syscall.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if e != nil {
		return nil, e
	}
	f := os.NewFile(uintptr(h), root)
	if f == nil {
		_ = syscall.CloseHandle(h)
		return nil, os.ErrInvalid
	}
	if _, e = wInfo(f, true); e != nil {
		_ = f.Close()
		return nil, e
	}
	if e = wRootVolume(f, root); e != nil {
		_ = f.Close()
		return nil, e
	}
	for i, leaf := range parts {
		acc = uint32(wAttr | wTraverse | wSync)
		if i == len(parts)-1 {
			acc = finalAccess | wSync
		}
		child, x := wOpenRelative(f, leaf, acc, wShare, wOpen, true, 0)
		_ = f.Close()
		if x != nil {
			return nil, x
		}
		if _, x = wInfo(child, true); x != nil {
			_ = child.Close()
			return nil, x
		}
		f = child
	}
	return f, nil
}

var wAdv = syscall.NewLazyDLL("advapi32.dll")
var wSecInfo = wAdv.NewProc("GetSecurityInfo")
var wSecControl = wAdv.NewProc("GetSecurityDescriptorControl")
var wValidSD = wAdv.NewProc("IsValidSecurityDescriptor")
var wValidACL = wAdv.NewProc("IsValidAcl")
var wGetACE = wAdv.NewProc("GetAce")
var wValidSID = wAdv.NewProc("IsValidSid")
var wSDDL = wAdv.NewProc("ConvertStringSecurityDescriptorToSecurityDescriptorW")

type wACL struct {
	Revision, Sbz1    byte
	Size, Count, Sbz2 uint16
}
type wACE struct {
	Type, Flags byte
	Size        uint16
	Mask        uint32
	SIDStart    uint32
}

func wCurrentSID() (string, error) {
	t, e := syscall.OpenCurrentProcessToken()
	if e != nil {
		return "", e
	}
	defer t.Close()
	u, e := t.GetTokenUser()
	if e != nil || u == nil || u.User.Sid == nil {
		return "", bad("Windows account SID unavailable")
	}
	s, e := u.User.Sid.String()
	runtime.KeepAlive(u)
	if e != nil || !strings.HasPrefix(s, "S-1-") {
		return "", bad("Windows account SID unavailable")
	}
	return s, nil
}
func wSIDString(s *syscall.SID) (string, error) {
	if s == nil {
		return "", bad("missing SID")
	}
	ok, _, _ := wValidSID.Call(uintptr(unsafe.Pointer(s)))
	if ok == 0 {
		return "", bad("invalid SID")
	}
	return s.String()
}
func wPrivate(f *os.File, user string, strict bool) error {
	var owner *syscall.SID
	var acl *wACL
	var sd *byte
	r, _, _ := wSecInfo.Call(f.Fd(), 1, 5, uintptr(unsafe.Pointer(&owner)), 0, uintptr(unsafe.Pointer(&acl)), 0, uintptr(unsafe.Pointer(&sd)))
	runtime.KeepAlive(f)
	if r != 0 {
		return syscall.Errno(r)
	}
	if sd == nil {
		return bad("missing Windows security descriptor")
	}
	defer syscall.LocalFree(syscall.Handle(uintptr(unsafe.Pointer(sd))))
	valid, _, _ := wValidSD.Call(uintptr(unsafe.Pointer(sd)))
	if valid == 0 {
		return bad("invalid Windows security descriptor")
	}
	s, e := wSIDString(owner)
	if e != nil || s != user || acl == nil {
		return bad("Windows journal must be owned by current account with non-null DACL")
	}
	var control uint16
	var revision uint32
	valid, _, _ = wSecControl.Call(uintptr(unsafe.Pointer(sd)), uintptr(unsafe.Pointer(&control)), uintptr(unsafe.Pointer(&revision)))
	if valid == 0 || control&4 == 0 || (strict && control&0x1000 == 0) {
		return bad("Windows journal DACL not present/protected")
	}
	valid, _, _ = wValidACL.Call(uintptr(unsafe.Pointer(acl)))
	if valid == 0 || acl.Size < 8 || acl.Count > 256 {
		return bad("invalid or overly complex Windows ACL")
	}
	self := false
	base := uintptr(unsafe.Pointer(acl))
	for i := uint16(0); i < acl.Count; i++ {
		var ace *wACE
		ok, _, _ := wGetACE.Call(uintptr(unsafe.Pointer(acl)), uintptr(i), uintptr(unsafe.Pointer(&ace)))
		addr := uintptr(unsafe.Pointer(ace))
		if ok == 0 || ace == nil || addr < base+8 || addr > base+uintptr(acl.Size)-8 {
			return bad("invalid Windows ACL entry address")
		}
		if ace.Size < 16 || uintptr(ace.Size) > base+uintptr(acl.Size)-addr || (ace.Type != 0 && ace.Type != 1) {
			return bad("unrecognized Windows ACL entry")
		}
		raw := unsafe.Slice((*byte)(unsafe.Pointer(ace)), int(ace.Size))
		if raw[9] > 15 || 16+4*int(raw[9]) > len(raw) {
			return bad("invalid ACL SID bounds")
		}
		target, e := wSIDString((*syscall.SID)(unsafe.Pointer(&ace.SIDStart)))
		if e != nil {
			return e
		}
		if ace.Type == 1 {
			if strict {
				return bad("unexpected Windows deny ACE in explicit policy")
			}
			continue
		}
		if target == user {
			if ace.Flags&8 == 0 {
				self = true
			}
			continue
		}
		if target == "S-1-5-18" || (!strict && (target == "S-1-5-32-544" || (target == "S-1-3-0" && ace.Flags&8 != 0))) {
			continue
		}
		return bad("Windows journal policy grants another ordinary account access")
	}
	if !self {
		return bad("Windows current account lacks effective private allow ACE")
	}
	return nil
}
func wPrivateDescriptor(user string, dir bool) (uintptr, error) {
	flags := ""
	if dir {
		flags = "OICI"
	}
	sddl := "O:" + user + "D:P(A;" + flags + ";FA;;;SY)(A;" + flags + ";FA;;;" + user + ")"
	p, e := syscall.UTF16PtrFromString(sddl)
	if e != nil {
		return 0, e
	}
	var sd uintptr
	var n uint32
	ok, _, err := wSDDL.Call(uintptr(unsafe.Pointer(p)), 1, uintptr(unsafe.Pointer(&sd)), uintptr(unsafe.Pointer(&n)))
	runtime.KeepAlive(p)
	if ok == 0 || sd == 0 {
		return 0, fmt.Errorf("Windows private ACL creation: %w", err)
	}
	return sd, nil
}
