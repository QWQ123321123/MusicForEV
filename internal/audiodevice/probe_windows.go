//go:build windows

package audiodevice

import (
	"fmt"
	"runtime"
	"syscall"
	"unsafe"
)

// Windows exposes render endpoints through the Core Audio MMDevice API. We
// create the enumerator per probe and release it before returning, on a
// locked OS thread that owns the COM apartment for the duration of the call.

type guid struct {
	data1 uint32
	data2 uint16
	data3 uint16
	data4 [8]byte
}

var (
	clsidMMDeviceEnumerator = guid{0xbcde0395, 0xe52f, 0x467c, [8]byte{0x8e, 0x3d, 0xc4, 0x57, 0x92, 0x91, 0x69, 0x2e}}
	iidIMMDeviceEnumerator  = guid{0xa95664d2, 0x9614, 0x4f35, [8]byte{0xa7, 0x46, 0xde, 0x8d, 0xb6, 0x36, 0x17, 0xe6}}

	ole32              = syscall.NewLazyDLL("ole32.dll")
	procCoInitializeEx = ole32.NewProc("CoInitializeEx")
	procCoCreate       = ole32.NewProc("CoCreateInstance")
	procCoTaskMemFree  = ole32.NewProc("CoTaskMemFree")
	procCoUninitialize = ole32.NewProc("CoUninitialize")
)

const (
	clsctxAll             = 0x17
	coinitMultithreaded   = 0x0
	rpcEChangedMode       = 0x80010106
	eRender               = 0
	eConsole              = 0
	deviceStateActive     = 0x1
	enumAudioEndpoints    = 3
	getDefaultAudioOutput = 4
	collectionGetCount    = 3
	collectionItem        = 4
	deviceGetID           = 5
)

func failed(hr uintptr) bool { return int32(uint32(hr)) < 0 }

func hresult(what string, hr uintptr) error {
	return fmt.Errorf("audiodevice: %s failed (HRESULT %#08x)", what, uint32(hr))
}

// comCall calls method i of the COM interface obj.
//
//go:uintptrescapes
func comCall(obj uintptr, i int, args ...uintptr) uintptr {
	var a [16]uintptr
	a[0] = obj
	n := copy(a[1:], args)
	r, _, _ := syscall.SyscallN(method(obj, i), a[:n+1]...)
	return r
}

func method(obj uintptr, i int) uintptr {
	vtbl := *(*uintptr)(native(obj))
	return *(*uintptr)(unsafe.Add(native(vtbl), i*int(unsafe.Sizeof(uintptr(0)))))
}

func native(addr uintptr) unsafe.Pointer { return *(*unsafe.Pointer)(unsafe.Pointer(&addr)) }

func release(obj uintptr) {
	if obj != 0 {
		comCall(obj, 2)
	}
}

func probeDefault() (Snapshot, error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	hr, _, _ := procCoInitializeEx.Call(0, coinitMultithreaded)
	if failed(hr) && uint32(hr) != rpcEChangedMode {
		return Snapshot{}, hresult("CoInitializeEx", hr)
	}
	// CoInitializeEx reports S_FALSE when this thread already owns an
	// apartment, and RPC_E_CHANGED_MODE when it is STA. COM still works in
	// both cases, but only a fresh S_OK may be balanced by CoUninitialize.
	if hr == 0 {
		defer procCoUninitialize.Call()
	}

	var enumerator uintptr
	hr, _, _ = procCoCreate.Call(
		uintptr(unsafe.Pointer(&clsidMMDeviceEnumerator)), 0, clsctxAll,
		uintptr(unsafe.Pointer(&iidIMMDeviceEnumerator)), uintptr(unsafe.Pointer(&enumerator)),
	)
	if failed(hr) || enumerator == 0 {
		return Snapshot{}, hresult("CoCreateInstance(MMDeviceEnumerator)", hr)
	}
	defer release(enumerator)

	var collection uintptr
	hr = comCall(enumerator, enumAudioEndpoints, eRender, deviceStateActive, uintptr(unsafe.Pointer(&collection)))
	if failed(hr) || collection == 0 {
		return Snapshot{}, hresult("EnumAudioEndpoints", hr)
	}
	defer release(collection)

	var count uint32
	hr = comCall(collection, collectionGetCount, uintptr(unsafe.Pointer(&count)))
	if failed(hr) {
		return Snapshot{}, hresult("IMMDeviceCollection.GetCount", hr)
	}
	active := make([]string, 0, count)
	for i := uint32(0); i < count; i++ {
		var device uintptr
		hr = comCall(collection, collectionItem, uintptr(i), uintptr(unsafe.Pointer(&device)))
		if failed(hr) || device == 0 {
			continue
		}
		id, err := deviceID(device)
		release(device)
		if err == nil && id != "" {
			active = append(active, id)
		}
	}

	var def uintptr
	hr = comCall(enumerator, getDefaultAudioOutput, eRender, eConsole, uintptr(unsafe.Pointer(&def)))
	if failed(hr) || def == 0 {
		// No default output (all devices gone): keep the active list so a later
		// disappearing default is still detected.
		return Snapshot{ActiveIDs: active}, nil
	}
	id, err := deviceID(def)
	release(def)
	if err != nil {
		return Snapshot{}, err
	}
	return Snapshot{DefaultID: id, ActiveIDs: active}, nil
}

func deviceID(device uintptr) (string, error) {
	var raw *uint16
	hr := comCall(device, deviceGetID, uintptr(unsafe.Pointer(&raw)))
	if failed(hr) || raw == nil {
		return "", hresult("IMMDevice.GetId", hr)
	}
	defer procCoTaskMemFree.Call(uintptr(unsafe.Pointer(raw)))
	n := 0
	for p := unsafe.Pointer(raw); *(*uint16)(p) != 0; p = unsafe.Add(p, 2) {
		n++
	}
	return syscall.UTF16ToString(unsafe.Slice(raw, n)), nil
}
