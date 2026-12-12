//go:build windows && cgo

package window

import (
	"runtime"
	"strings"
	"sync"
	"syscall"
	"unsafe"

	xwindows "golang.org/x/sys/windows"
)

const (
	// IFileOpenDialog / IShellItem vtable slots (see the IFileDialog layout).
	vtblRelease        = 2
	vtblShow           = 3
	vtblSetOptions     = 9
	vtblSetFolder      = 12
	vtblSetTitle       = 17
	vtblSetFileTypes   = 4
	vtblGetResults     = 27
	vtblGetCount       = 7 // IShellItemArray
	vtblGetItemAt      = 8
	vtblGetDisplayName = 5

	// FOS_* dialog options.
	fosAllowMultiSelect = 0x00000200
	fosPathMustExist    = 0x00000800
	fosFileMustExist    = 0x00001000
	fosNoChangeDir      = 0x00000008
	fosPickFolders      = 0x00000020
	fosForceFileSystem  = 0x00000040

	sigdnFileSystemPath = 0x80058000

	comInitApartmentThreaded = 0x00000002
	clsctxInprocServer       = 0x00000001
	hresultCancelled         = uintptr(0x800704C7) // HRESULT_FROM_WIN32(ERROR_CANCELLED)
	sOK                      = 0
)

// guid mirrors the Win32 GUID/CLSID/IID layout used by the COM entry points.
type guid struct {
	Data1 uint32
	Data2 uint16
	Data3 uint16
	Data4 [8]uint8
}

var (
	clsidFileOpenDialog = guid{0xDC1C5A9C, 0xE88A, 0x4DDE, [8]uint8{0xA5, 0xA1, 0x60, 0xF8, 0x2A, 0x20, 0xAE, 0xF7}}
	iidIFileOpenDialog  = guid{0xD57C7288, 0xD4AD, 0x4768, [8]uint8{0xBE, 0x02, 0x9D, 0x96, 0x95, 0x32, 0xD9, 0x60}}
	iidIShellItem       = guid{0x43826D1E, 0xE718, 0x42EE, [8]uint8{0xBC, 0x55, 0xA2, 0xE2, 0x61, 0xC3, 0x7B, 0xFE}}
)

var (
	coTaskMemFree               func(unsafe.Pointer)
	coInitializeEx              func(uintptr, uint32) int32
	coUninitialize              func()
	coCreateInstance            func(*guid, unsafe.Pointer, uint32, *guid, *unsafe.Pointer) int32
	shCreateItemFromParsingName func(*uint16, unsafe.Pointer, *guid, *unsafe.Pointer) int32
)

var loadWindowsFileDialog = sync.OnceFunc(func() {
	ole32 := xwindows.NewLazySystemDLL("ole32.dll")
	coTaskMemFreeAddr := ole32.NewProc("CoTaskMemFree").Addr()
	coInitializeExAddr := ole32.NewProc("CoInitializeEx").Addr()
	coUninitializeAddr := ole32.NewProc("CoUninitialize").Addr()
	coCreateInstanceAddr := ole32.NewProc("CoCreateInstance").Addr()
	shCreateItemFromParsingNameAddr := shell32.NewProc("SHCreateItemFromParsingName").Addr()
	coTaskMemFree = func(memory unsafe.Pointer) {
		syscall.SyscallN(coTaskMemFreeAddr, uintptr(memory))
	}

	coInitializeEx = func(reserved uintptr, flags uint32) int32 {
		result, _, _ := syscall.SyscallN(coInitializeExAddr, reserved, uintptr(flags))
		return int32(result)
	}

	coUninitialize = func() {
		syscall.SyscallN(coUninitializeAddr)
	}

	coCreateInstance = func(class *guid, outer unsafe.Pointer, context uint32, iid *guid, out *unsafe.Pointer) int32 {
		result, _, _ := syscall.SyscallN(coCreateInstanceAddr,
			uintptr(unsafe.Pointer(class)), uintptr(outer), uintptr(context),
			uintptr(unsafe.Pointer(iid)), uintptr(unsafe.Pointer(out)))
		return int32(result)
	}

	shCreateItemFromParsingName = func(path *uint16, context unsafe.Pointer, iid *guid, out *unsafe.Pointer) int32 {
		result, _, _ := syscall.SyscallN(shCreateItemFromParsingNameAddr,
			uintptr(unsafe.Pointer(path)), uintptr(context), uintptr(unsafe.Pointer(iid)),
			uintptr(unsafe.Pointer(out)))
		return int32(result)
	}
})

func openNativeFileDialog(context *Context, options FileDialogOptions) ([]string, error) {
	owner := hwnd(0)
	if context != nil {
		owner = context.window
	}
	loadWindowsFileDialog()
	// COM apartments are thread-local. Keep the dialog and its COM objects on
	// the same OS thread, including when callers invoke this from a worker.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	// Both S_OK and S_FALSE are successful initializations and require one
	// matching CoUninitialize. A negative HRESULT means the caller's existing
	// apartment mode must be preserved.
	if result := coInitializeEx(0, comInitApartmentThreaded); result >= 0 {
		defer coUninitialize()
	}
	var dialog unsafe.Pointer
	if coCreateInstance(&clsidFileOpenDialog, nil, clsctxInprocServer, &iidIFileOpenDialog, &dialog) != sOK || dialog == nil {
		return nil, ErrFileDialogUnavailable
	}
	defer comCall(comSlot(dialog, vtblRelease), uintptr(dialog))

	flags := uintptr(fosForceFileSystem | fosNoChangeDir | fosPathMustExist | fosFileMustExist)
	if options.Mode == FileDialogFolder {
		flags |= fosPickFolders
	} else {
		if options.Mode == FileDialogMultipleFiles {
			flags |= fosAllowMultiSelect
		}
		formats := windowsDialogFilters(options.Filters)
		result := comCall(comSlot(dialog, vtblSetFileTypes), uintptr(dialog), uintptr(len(formats)), uintptr(unsafe.Pointer(&formats[0])))
		runtime.KeepAlive(formats)
		if result != sOK {
			return nil, ErrFileDialogUnavailable
		}
	}
	if comCall(comSlot(dialog, vtblSetOptions), uintptr(dialog), flags) != sOK {
		return nil, ErrFileDialogUnavailable
	}
	if options.Title != "" {
		title := mustUTF16Ptr(options.Title)
		result := comCall(comSlot(dialog, vtblSetTitle), uintptr(dialog), uintptr(unsafe.Pointer(title)))
		runtime.KeepAlive(title)
		if result != sOK {
			return nil, ErrFileDialogUnavailable
		}
	}
	if options.DefaultPath != "" {
		initial := mustUTF16Ptr(options.DefaultPath)
		var item unsafe.Pointer
		if shCreateItemFromParsingName(initial, nil, &iidIShellItem, &item) == sOK && item != nil {
			result := comCall(comSlot(dialog, vtblSetFolder), uintptr(dialog), uintptr(item))
			comCall(comSlot(item, vtblRelease), uintptr(item))
			runtime.KeepAlive(initial)
			if result != sOK {
				return nil, ErrFileDialogUnavailable
			}
		} else {
			runtime.KeepAlive(initial)
		}
	}
	if result := comCall(comSlot(dialog, vtblShow), uintptr(dialog), uintptr(owner)); result != sOK {
		if result == hresultCancelled {
			return nil, nil
		}
		return nil, ErrFileDialogUnavailable
	}
	var items unsafe.Pointer
	if comCall(comSlot(dialog, vtblGetResults), uintptr(dialog), uintptr(unsafe.Pointer(&items))) != sOK || items == nil {
		return nil, ErrFileDialogUnavailable
	}
	defer comCall(comSlot(items, vtblRelease), uintptr(items))
	var count uint32
	if comCall(comSlot(items, vtblGetCount), uintptr(items), uintptr(unsafe.Pointer(&count))) != sOK {
		return nil, ErrFileDialogUnavailable
	}
	paths := make([]string, count)
	for i := range count {
		var item unsafe.Pointer
		if comCall(comSlot(items, vtblGetItemAt), uintptr(items), uintptr(i), uintptr(unsafe.Pointer(&item))) != sOK || item == nil {
			return nil, ErrFileDialogUnavailable
		}
		path, err := shellItemPath(item)
		comCall(comSlot(item, vtblRelease), uintptr(item))
		if err != nil {
			return nil, err
		}
		paths[i] = path
	}
	return paths, nil
}

func shellItemPath(item unsafe.Pointer) (string, error) {
	var name *uint16
	if comCall(comSlot(item, vtblGetDisplayName), uintptr(item), uintptr(sigdnFileSystemPath), uintptr(unsafe.Pointer(&name))) != sOK || name == nil {
		return "", ErrFileDialogUnavailable
	}
	defer coTaskMemFree(unsafe.Pointer(name))
	return xwindows.UTF16PtrToString(name), nil
}

func comSlot(object unsafe.Pointer, slot int) uintptr {
	vtable := *(*unsafe.Pointer)(object)
	return (*[64]uintptr)(vtable)[slot]
}

//go:uintptrescapes
func comCall(procedure uintptr, arguments ...uintptr) uintptr {
	result, _, _ := syscall.SyscallN(procedure, arguments...)
	return result
}

// filterSpec is the COMDLG_FILTERSPEC ABI used by IFileDialog.SetFileTypes.
type filterSpec struct {
	name, pattern *uint16
}

func windowsDialogFilters(filters []FileDialogFilter) []filterSpec {
	specs := make([]filterSpec, 0, len(filters)+1)
	for _, filter := range filters {
		patterns := make([]string, len(filter.Extensions))
		for i, extension := range filter.Extensions {
			patterns[i] = fileDialogGlob(extension)
		}
		specs = append(specs, filterSpec{mustUTF16Ptr(filter.Name), mustUTF16Ptr(strings.Join(patterns, ";"))})
	}
	return append(specs, filterSpec{mustUTF16Ptr("All files"), mustUTF16Ptr("*.*")})
}
