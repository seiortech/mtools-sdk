//go:build windows

package bindiscover

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"unicode/utf16"
	"unsafe"
)

type windowsGUID struct {
	Data1 uint32
	Data2 uint16
	Data3 uint16
	Data4 [8]byte
}

var (
	shell32DLL              = syscall.NewLazyDLL("shell32.dll")
	procSHGetKnownFolderPath = shell32DLL.NewProc("SHGetKnownFolderPath")
	ole32DLL                = syscall.NewLazyDLL("ole32.dll")
	procCoTaskMemFree       = ole32DLL.NewProc("CoTaskMemFree")

	folderIDProfile         = windowsGUID{0x5E6C858F, 0x0E22, 0x4760, [8]byte{0x9A, 0xFE, 0xEA, 0x33, 0x17, 0xB6, 0x71, 0x73}}
	folderIDLocalAppData    = windowsGUID{0xF1B32785, 0x6FBA, 0x4FCF, [8]byte{0x9D, 0x55, 0x7B, 0x8E, 0x7F, 0x15, 0x70, 0x91}}
	folderIDRoamingAppData  = windowsGUID{0x3EB685DB, 0x65F9, 0x4CF6, [8]byte{0xA0, 0x3A, 0xE3, 0xEF, 0x65, 0x72, 0x9F, 0x3D}}
	folderIDProgramFiles    = windowsGUID{0x905E63B6, 0xC1BF, 0x494E, [8]byte{0xB2, 0x9C, 0x65, 0xB7, 0x32, 0xD3, 0xD2, 0x1A}}
	folderIDProgramFilesX86 = windowsGUID{0x7C5A40EF, 0xA0FB, 0x4BFC, [8]byte{0x87, 0x4A, 0xC0, 0xF2, 0xE0, 0xB9, 0xFA, 0x8E}}
	folderIDProgramData     = windowsGUID{0x62AB5D82, 0xFDC1, 0x4DC3, [8]byte{0xA9, 0xDD, 0x07, 0x0D, 0x1D, 0x49, 0x5D, 0x97}}
)

const (
	winEnvUserSubkey   = `Environment`
	winEnvSystemSubkey = `SYSTEM\CurrentControlSet\Control\Session Manager\Environment`
)

func platformSearchLocations(names []string) []searchLocation {
	known := windowsKnownEnv()
	locs := make([]searchLocation, 0, 32)

	appendPathList := func(raw string) {
		for _, entry := range filepath.SplitList(raw) {
			expanded := strings.TrimSpace(expandWindowsEnvVars(strings.Trim(entry, `"`), known))
			if expanded == "" || !filepath.IsAbs(expanded) {
				continue
			}
			clean := filepath.Clean(expanded)
			locs = append(locs, searchLocation{
				dir:    clean,
				source: classifyWindowsDirSource(clean, SourcePath),
			})
		}
	}

	// 1. Current process PATH (if present).
	appendPathList(os.Getenv("PATH"))

	// 2. Real User & System PATH from Registry (critical inside restricted sidecars).
	if userPath := readRegString(syscall.HKEY_CURRENT_USER, winEnvUserSubkey, "Path"); userPath != "" {
		appendPathList(userPath)
	}
	if sysPath := readRegString(syscall.HKEY_LOCAL_MACHINE, winEnvSystemSubkey, "Path"); sysPath != "" {
		appendPathList(sysPath)
	}

	// 3. WinGet Links and Packages (bounded depth <= 3).
	if localAppData := known["LOCALAPPDATA"]; localAppData != "" {
		locs = append(locs,
			searchLocation{
				dir:    filepath.Join(localAppData, "Microsoft", "WinGet", "Links"),
				source: SourceWinGet,
			},
			searchLocation{
				dir:      filepath.Join(localAppData, "Microsoft", "WinGet", "Packages"),
				source:   SourceWinGet,
				maxDepth: 3,
			},
		)
	}

	// 4. Scoop shims and current app binaries.
	scoopRoots := uniqueNonEmptyStrings(
		known["SCOOP"],
		joinIfNonEmpty(known["USERPROFILE"], "scoop"),
		joinIfNonEmpty(known["PROGRAMDATA"], "scoop"),
	)
	for _, root := range scoopRoots {
		locs = append(locs,
			searchLocation{dir: filepath.Join(root, "shims"), source: SourceScoop},
			searchLocation{dir: filepath.Join(root, "apps"), source: SourceScoop, scoopAppsRoot: true},
		)
	}

	// 5. Chocolatey bin.
	chocoRoot := known["CHOCOLATEYINSTALL"]
	if chocoRoot == "" && known["PROGRAMDATA"] != "" {
		chocoRoot = filepath.Join(known["PROGRAMDATA"], "chocolatey")
	}
	if chocoRoot != "" {
		locs = append(locs, searchLocation{
			dir:    filepath.Join(chocoRoot, "bin"),
			source: SourceChocolatey,
		})
	}

	// 6. Common manual & vendor installation directories.
	if hasAnyName(names, "ffmpeg", "ffprobe") {
		locs = append(locs, searchLocation{dir: `C:\ffmpeg\bin`, source: SourceSystem})
		if pf := known["PROGRAMFILES"]; pf != "" {
			locs = append(locs,
				searchLocation{dir: filepath.Join(pf, "ffmpeg", "bin"), source: SourceSystem},
				searchLocation{dir: filepath.Join(pf, "FFmpeg", "bin"), source: SourceSystem},
			)
		}
		if pf86 := known["PROGRAMFILES(X86)"]; pf86 != "" {
			locs = append(locs,
				searchLocation{dir: filepath.Join(pf86, "ffmpeg", "bin"), source: SourceSystem},
				searchLocation{dir: filepath.Join(pf86, "FFmpeg", "bin"), source: SourceSystem},
			)
		}
	}
	if hasAnyName(names, "soffice", "libreoffice") {
		if pf := known["PROGRAMFILES"]; pf != "" {
			locs = append(locs, searchLocation{dir: filepath.Join(pf, "LibreOffice", "program"), source: SourceSystem})
		}
		if pf86 := known["PROGRAMFILES(X86)"]; pf86 != "" {
			locs = append(locs, searchLocation{dir: filepath.Join(pf86, "LibreOffice", "program"), source: SourceSystem})
		}
	}

	return locs
}

func windowsKnownEnv() map[string]string {
	m := make(map[string]string, 12)
	set := func(k, v string) {
		if v = strings.TrimSpace(v); v != "" && filepath.IsAbs(v) {
			m[strings.ToUpper(k)] = filepath.Clean(v)
		}
	}

	set("USERPROFILE", knownFolderPath(folderIDProfile))
	set("LOCALAPPDATA", knownFolderPath(folderIDLocalAppData))
	set("APPDATA", knownFolderPath(folderIDRoamingAppData))
	set("PROGRAMFILES", knownFolderPath(folderIDProgramFiles))
	set("PROGRAMFILES(X86)", knownFolderPath(folderIDProgramFilesX86))
	set("PROGRAMDATA", knownFolderPath(folderIDProgramData))

	sysRoot := os.Getenv("SystemRoot")
	if sysRoot == "" {
		sysRoot = os.Getenv("windir")
	}
	if sysRoot == "" {
		sysRoot = `C:\Windows`
	}
	set("SYSTEMROOT", sysRoot)
	set("WINDIR", sysRoot)
	if vol := filepath.VolumeName(sysRoot); vol != "" {
		m["SYSTEMDRIVE"] = vol
	}

	if scoop := readRegString(syscall.HKEY_CURRENT_USER, winEnvUserSubkey, "SCOOP"); scoop != "" {
		set("SCOOP", expandWindowsEnvVars(scoop, m))
	} else if scoop := readRegString(syscall.HKEY_LOCAL_MACHINE, winEnvSystemSubkey, "SCOOP"); scoop != "" {
		set("SCOOP", expandWindowsEnvVars(scoop, m))
	}
	if choco := readRegString(syscall.HKEY_CURRENT_USER, winEnvUserSubkey, "ChocolateyInstall"); choco != "" {
		set("CHOCOLATEYINSTALL", expandWindowsEnvVars(choco, m))
	} else if choco := readRegString(syscall.HKEY_LOCAL_MACHINE, winEnvSystemSubkey, "ChocolateyInstall"); choco != "" {
		set("CHOCOLATEYINSTALL", expandWindowsEnvVars(choco, m))
	}

	return m
}

func knownFolderPath(id windowsGUID) string {
	var ptr *uint16
	r1, _, _ := procSHGetKnownFolderPath.Call(
		uintptr(unsafe.Pointer(&id)),
		0,
		0,
		uintptr(unsafe.Pointer(&ptr)),
	)
	if r1 != 0 || ptr == nil {
		return ""
	}
	defer procCoTaskMemFree.Call(uintptr(unsafe.Pointer(ptr)))

	// Read NUL-terminated UTF-16 string safely (bounded at 32768 code units).
	const maxUTF16 = 32768
	u16 := unsafe.Slice(ptr, maxUTF16)
	n := 0
	for n < maxUTF16 && u16[n] != 0 {
		n++
	}
	return string(utf16.Decode(u16[:n]))
}

func readRegString(root syscall.Handle, subkey, valueName string) string {
	subkeyPtr, err := syscall.UTF16PtrFromString(subkey)
	if err != nil {
		return ""
	}
	var h syscall.Handle
	if err := syscall.RegOpenKeyEx(root, subkeyPtr, 0, syscall.KEY_QUERY_VALUE, &h); err != nil {
		return ""
	}
	defer syscall.RegCloseKey(h)

	namePtr, err := syscall.UTF16PtrFromString(valueName)
	if err != nil {
		return ""
	}
	var typ uint32
	var size uint32
	if err := syscall.RegQueryValueEx(h, namePtr, nil, &typ, nil, &size); err != nil || size == 0 {
		return ""
	}
	if typ != syscall.REG_SZ && typ != syscall.REG_EXPAND_SZ {
		return ""
	}
	// Cap registry string reads at 1 MiB.
	if size > 1<<20 {
		return ""
	}
	buf := make([]uint16, (size+1)/2)
	if err := syscall.RegQueryValueEx(h, namePtr, nil, &typ, (*byte)(unsafe.Pointer(&buf[0])), &size); err != nil {
		return ""
	}
	return syscall.UTF16ToString(buf)
}

// expandWindowsEnvVars expands %VAR% placeholders using known (case-insensitive)
// before falling back to os.Getenv so sandboxed sidecar profile env vars are bypassed.
func expandWindowsEnvVars(raw string, known map[string]string) string {
	if !strings.ContainsRune(raw, '%') {
		return raw
	}
	var b strings.Builder
	b.Grow(len(raw))
	for i := 0; i < len(raw); {
		if raw[i] != '%' {
			b.WriteByte(raw[i])
			i++
			continue
		}
		end := strings.IndexByte(raw[i+1:], '%')
		if end <= 0 {
			b.WriteByte(raw[i])
			i++
			continue
		}
		name := raw[i+1 : i+1+end]
		if val, ok := known[strings.ToUpper(name)]; ok && val != "" {
			b.WriteString(val)
		} else if envVal := os.Getenv(name); envVal != "" {
			b.WriteString(envVal)
		} else {
			b.WriteString(raw[i : i+2+end])
		}
		i += end + 2
	}
	return b.String()
}

func classifyWindowsDirSource(dir string, fallback Source) Source {
	lower := strings.ToLower(filepath.ToSlash(dir))
	switch {
	case strings.Contains(lower, "/microsoft/winget/"):
		return SourceWinGet
	case strings.Contains(lower, "/scoop/shims") || strings.Contains(lower, "/scoop/apps/"):
		return SourceScoop
	case strings.Contains(lower, "/chocolatey/bin") || strings.Contains(lower, "/chocolatey/lib/"):
		return SourceChocolatey
	default:
		return fallback
	}
}

func joinIfNonEmpty(base, elem string) string {
	if strings.TrimSpace(base) == "" {
		return ""
	}
	return filepath.Join(base, elem)
}

func uniqueNonEmptyStrings(vals ...string) []string {
	out := make([]string, 0, len(vals))
	seen := make(map[string]bool, len(vals))
	for _, v := range vals {
		v = strings.TrimSpace(v)
		if v == "" {
			continue
		}
		key := strings.ToLower(filepath.Clean(v))
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, filepath.Clean(v))
	}
	return out
}
