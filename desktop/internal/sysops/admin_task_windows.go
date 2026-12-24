//go:build windows

package sysops

import (
	"context"
	"errors"
	"fmt"
	"os"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	shellExecuteEx      = windows.NewLazySystemDLL("shell32.dll").NewProc("ShellExecuteExW")
	getForegroundWindow = windows.NewLazySystemDLL("user32.dll").NewProc("GetForegroundWindow")

	errAdminDeclined = errors.New("izin administrator tidak diberikan")
)

const (
	seeMaskNoCloseProcess = 0x00000040
	seeMaskNoAsync        = 0x00000100
	adminTaskTimeout      = 45 * time.Second
)

// shellExecuteInfo mirrors SHELLEXECUTEINFOW.
type shellExecuteInfo struct {
	size       uint32
	mask       uint32
	window     uintptr
	verb       *uint16
	file       *uint16
	parameters *uint16
	directory  *uint16
	show       int32
	instance   uintptr
	idList     uintptr
	class      *uint16
	classKey   uintptr
	hotKey     uint32
	icon       uintptr
	process    windows.Handle
}

// RunAdminTask performs the task in args, if there is one. main calls it before opening a window.
func RunAdminTask(args []string) (exitCode int, ours bool) {
	task, ours, err := parseAdminTask(args)
	if !ours {
		return 0, false
	}
	if err != nil {
		return 2, true
	}
	ctx, cancel := context.WithTimeout(context.Background(), adminTaskTimeout-5*time.Second)
	defer cancel()
	switch task.Kind {
	case "allow":
		err = allowThisProgram(ctx, task.Port)
	case "revoke":
		err = revokeThisProgram(ctx, task.Port)
	case "static":
		err = setStaticIP(ctx, task.Static)
	case "dhcp":
		err = setDHCP(ctx, task.Static.InterfaceName)
	}
	if err != nil {
		return 1, true
	}
	return 0, true
}

// asAdmin runs task directly when this process may, and otherwise asks Windows for the rights.
func asAdmin(ctx context.Context, task adminTask, direct func(context.Context) error) error {
	if windows.GetCurrentProcessToken().IsElevated() {
		return direct(ctx)
	}
	args, err := task.args()
	if err != nil {
		return err
	}
	exe, err := os.Executable()
	if err != nil {
		return fmt.Errorf("find this program: %w", err)
	}
	return runAsAdmin(exe, args, "runas")
}

func runAsAdmin(exe, args, verb string) error {
	verbPtr, err := windows.UTF16PtrFromString(verb)
	if err != nil {
		return err
	}
	exePtr, err := windows.UTF16PtrFromString(exe)
	if err != nil {
		return err
	}
	argsPtr, err := windows.UTF16PtrFromString(args)
	if err != nil {
		return err
	}
	// With an owner window the question from Windows opens in front of the panel.
	owner, _, _ := getForegroundWindow.Call()
	info := shellExecuteInfo{
		mask: seeMaskNoCloseProcess | seeMaskNoAsync, window: owner,
		verb: verbPtr, file: exePtr, parameters: argsPtr, show: windows.SW_HIDE,
	}
	info.size = uint32(unsafe.Sizeof(info))
	if ok, _, callErr := shellExecuteEx.Call(uintptr(unsafe.Pointer(&info))); ok == 0 {
		if errors.Is(callErr, windows.ERROR_CANCELLED) {
			return errAdminDeclined
		}
		return fmt.Errorf("ask for administrator rights: %w", callErr)
	}
	if info.process == 0 {
		return errors.New("Windows did not start the admin task")
	}
	defer windows.CloseHandle(info.process)
	event, err := windows.WaitForSingleObject(info.process, uint32(adminTaskTimeout.Milliseconds()))
	if err != nil {
		return fmt.Errorf("wait for the admin task: %w", err)
	}
	if event != windows.WAIT_OBJECT_0 {
		return errors.New("Windows terlalu lama menjawab")
	}
	var code uint32
	if err := windows.GetExitCodeProcess(info.process, &code); err != nil {
		return fmt.Errorf("read the admin task result: %w", err)
	}
	if code != 0 {
		return errors.New("Windows menolak perubahan ini")
	}
	return nil
}

// adminResult turns the outcome into what the panel shows.
func adminResult(err error, done, failed, manual string) ActionResult {
	if err == nil {
		return ActionResult{Success: true, Message: done}
	}
	if errors.Is(err, errAdminDeclined) {
		return ActionResult{NeedsElevation: true, Message: "Izin administrator tidak diberikan, jadi belum ada yang berubah.", ManualCommand: manual}
	}
	return ActionResult{Message: failed + " " + err.Error() + ".", ManualCommand: manual}
}
