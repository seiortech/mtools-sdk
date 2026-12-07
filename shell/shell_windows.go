//go:build windows

package shell

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"unsafe"
)

var (
	modOle32   = syscall.NewLazyDLL("ole32.dll")
	modShell32 = syscall.NewLazyDLL("shell32.dll")

	procCoInitializeEx             = modOle32.NewProc("CoInitializeEx")
	procCoUninitialize             = modOle32.NewProc("CoUninitialize")
	procILCreateFromPathW          = modShell32.NewProc("ILCreateFromPathW")
	procILFree                     = modShell32.NewProc("ILFree")
	procSHOpenFolderAndSelectItems = modShell32.NewProc("SHOpenFolderAndSelectItems")
	procShellExecuteW              = modShell32.NewProc("ShellExecuteW")
)

const (
	coinitApartmentThreaded = 0x2
	coinitDisableOle1DDE    = 0x4

	hresultSOK             = 0x00000000
	hresultSFalse          = 0x00000001
	hresultRPCChangedMode  = 0x80010106
	swShowNormal           = 1
)

// Test hooks; replaced only in package tests.
var (
	winRevealNative     = revealViaSHOpenFolderAndSelectItems
	winRevealFallback   = revealViaExplorer
	winShellExecuteOpen = shellExecuteOpen
)

func platformReveal(ctx context.Context, clean string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	winPath := normalizeWindowsShellPath(clean)
	if err := winRevealNative(winPath); err == nil {
		return nil
	} else {
		if err2 := winRevealFallback(ctx, winPath); err2 == nil {
			return nil
		} else {
			return fmt.Errorf("%w: native reveal (%v) and fallback (%v)", ErrLaunchFailed, err, err2)
		}
	}
}

func platformOpenFolder(ctx context.Context, clean string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return winShellExecuteOpen(normalizeWindowsShellPath(clean))
}

func platformOpenFile(ctx context.Context, clean string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return winShellExecuteOpen(normalizeWindowsShellPath(clean))
}

func platformOpenURL(ctx context.Context, rawURL string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return winShellExecuteOpen(rawURL)
}

// normalizeWindowsShellPath converts separators to backslashes and strips
// extended-length prefixes (\\?\ and \\?\UNC\) that ILCreateFromPathW and
// explorer.exe do not accept.
func normalizeWindowsShellPath(path string) string {
	p := filepath.Clean(path)
	if strings.HasPrefix(p, `\\?\UNC\`) {
		return `\\` + p[len(`\\?\UNC\`):]
	}
	if strings.HasPrefix(p, `\\?\`) && len(p) >= 6 && p[5] == ':' {
		drive := p[4]
		if ('A' <= drive && drive <= 'Z') || ('a' <= drive && drive <= 'z') {
			return p[4:]
		}
	}
	return p
}

func revealViaSHOpenFolderAndSelectItems(winPath string) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	hr, _, _ := procCoInitializeEx.Call(0, coinitApartmentThreaded|coinitDisableOle1DDE)
	hr32 := uint32(hr)
	switch hr32 {
	case hresultSOK, hresultSFalse:
		defer procCoUninitialize.Call()
	case hresultRPCChangedMode:
		// Thread already initialized COM in another apartment model; do not call CoUninitialize.
	default:
		return fmt.Errorf("%w: CoInitializeEx failed (0x%08x)", ErrLaunchFailed, hr32)
	}

	wpath, err := syscall.UTF16PtrFromString(winPath)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrInvalidPath, err)
	}
	pidl, _, _ := procILCreateFromPathW.Call(uintptr(unsafe.Pointer(wpath)))
	if pidl == 0 {
		return fmt.Errorf("%w: ILCreateFromPathW returned nil", ErrLaunchFailed)
	}
	defer procILFree.Call(pidl)

	hr, _, _ = procSHOpenFolderAndSelectItems.Call(pidl, 0, 0, 0)
	if int32(hr) < 0 {
		return fmt.Errorf("%w: SHOpenFolderAndSelectItems failed (0x%08x)", ErrLaunchFailed, uint32(hr))
	}
	return nil
}

func buildExplorerSelectCmdLine(winPath string) (string, error) {
	if strings.ContainsRune(winPath, '"') {
		return "", fmt.Errorf("%w: path contains double quote", ErrInvalidPath)
	}
	return `explorer.exe /select,"` + winPath + `"`, nil
}

func revealViaExplorer(ctx context.Context, winPath string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	cmdLine, err := buildExplorerSelectCmdLine(winPath)
	if err != nil {
		return err
	}
	cmd := exec.CommandContext(ctx, "explorer.exe")
	cmd.SysProcAttr = &syscall.SysProcAttr{CmdLine: cmdLine}
	err = cmd.Run()
	if err == nil {
		return nil
	}
	// explorer.exe notoriously exits with status 1 even on successful /select.
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) && exitErr.ExitCode() == 1 && ctx.Err() == nil {
		return nil
	}
	return fmt.Errorf("%w: explorer.exe: %w", ErrLaunchFailed, err)
}

func shellExecuteOpen(target string) error {
	verbPtr, err := syscall.UTF16PtrFromString("open")
	if err != nil {
		return fmt.Errorf("%w: %w", ErrInvalidPath, err)
	}
	targetPtr, err := syscall.UTF16PtrFromString(target)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrInvalidPath, err)
	}
	r, _, callErr := procShellExecuteW.Call(
		0,
		uintptr(unsafe.Pointer(verbPtr)),
		uintptr(unsafe.Pointer(targetPtr)),
		0,
		0,
		swShowNormal,
	)
	if r <= 32 {
		return fmt.Errorf("%w: ShellExecuteW error %d: %v", ErrLaunchFailed, r, callErr)
	}
	return nil
}
