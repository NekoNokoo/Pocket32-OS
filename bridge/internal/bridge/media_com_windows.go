package bridge

import (
	"math"
	"runtime"
	"syscall"
	"time"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
)

// WinRT/COM ABI for Windows x64. Keep every apartment-bound pointer inside
// the locked thread; callers receive only Go-owned strings and bitmaps.
var (
	mediaBase           = windows.NewLazySystemDLL("combase.dll")
	mediaInitialize     = mediaBase.NewProc("RoInitialize")
	mediaUninitialize   = mediaBase.NewProc("RoUninitialize")
	mediaGetFactory     = mediaBase.NewProc("RoGetActivationFactory")
	mediaString         = mediaBase.NewProc("WindowsCreateString")
	mediaDeleteString   = mediaBase.NewProc("WindowsDeleteString")
	mediaStringData     = mediaBase.NewProc("WindowsGetStringRawBuffer")
	mediaCreateInstance = windows.NewLazySystemDLL("ole32.dll").NewProc("CoCreateInstance")
	sessionStatics      = mediaGUID("{2050C4EE-11A0-57DE-AED7-C97C70338245}")
	asyncInfo           = mediaGUID("{00000036-0000-0000-C000-000000000046}")
	randomStream        = mediaGUID("{905A0FE1-BC53-11DF-8C49-001E4FC686DA}")
	inputStream         = mediaGUID("{905A0FE2-BC53-11DF-8C49-001E4FC686DA}")
	readerFactory       = mediaGUID("{D7527847-57DA-4E15-914C-06806699A098}")
	enumeratorClass     = mediaGUID("{BCDE0395-E52F-467C-8E3D-C4579291692E}")
	enumeratorInterface = mediaGUID("{A95664D2-9614-4F35-A746-DE8DB63617E6}")
	endpointVolume      = mediaGUID("{5CDF2C82-841E-4546-9722-0CF74078229A}")
)

func mediaGUID(id string) windows.GUID {
	value, err := windows.GUIDFromString(id)
	if err != nil {
		panic(err)
	}
	return value
}
func withMediaApartment(fn func()) bool {
	if runtime.GOARCH != "amd64" || mediaInitialize.Find() != nil {
		return false
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	hr, _, _ := mediaInitialize.Call(1) // RO_INIT_MULTITHREADED
	if int32(hr) < 0 {
		return false
	}
	defer mediaUninitialize.Call()
	fn()
	return true
}

type mediaCOM struct{ vtable *[32]uintptr }

// Slot numbers follow the Windows SDK vtables (IUnknown 0..2,
// IInspectable 3..5, WinRT interface methods from 6).
//
//go:uintptrescapes
func (o *mediaCOM) call(slot int, args ...uintptr) bool {
	if o == nil {
		return false
	}
	hr, _, _ := syscall.SyscallN(o.vtable[slot], append([]uintptr{uintptr(unsafe.Pointer(o))}, args...)...)
	return int32(hr) >= 0
}
func (o *mediaCOM) release() {
	if o != nil {
		o.call(2)
	}
}
func (o *mediaCOM) object(slot int, args ...uintptr) *mediaCOM {
	var result *mediaCOM
	if !o.call(slot, append(args, uintptr(unsafe.Pointer(&result)))...) {
		return nil
	}
	return result
}
func (o *mediaCOM) query(iid *windows.GUID) *mediaCOM {
	return o.object(0, uintptr(unsafe.Pointer(iid)))
}

func mediaFactory(name string, iid *windows.GUID) *mediaCOM {
	chars := utf16.Encode([]rune(name))
	var h uintptr
	hr, _, _ := mediaString.Call(uintptr(unsafe.Pointer(&chars[0])), uintptr(len(chars)), uintptr(unsafe.Pointer(&h)))
	if int32(hr) < 0 {
		return nil
	}
	defer mediaDeleteString.Call(h)
	var factory *mediaCOM
	hr, _, _ = mediaGetFactory.Call(h, uintptr(unsafe.Pointer(iid)), uintptr(unsafe.Pointer(&factory)))
	if int32(hr) < 0 {
		return nil
	}
	return factory
}

func (o *mediaCOM) label(slot int) string {
	var h uintptr
	if !o.call(slot, uintptr(unsafe.Pointer(&h))) || h == 0 {
		return ""
	}
	defer mediaDeleteString.Call(h)
	var n uint32
	ptr, _, _ := mediaStringData.Call(h, uintptr(unsafe.Pointer(&n)))
	if ptr == 0 {
		return ""
	}
	return mediaLabel(string(utf16.Decode(unsafe.Slice((*uint16)(unsafe.Pointer(ptr)), min(n, 1024)))))
}

// Wait for IAsyncOperation<T> only off the transport goroutine. An
// indeterminate result must never cause a duplicate media key injection.
func (op *mediaCOM) await(result unsafe.Pointer) bool {
	if op == nil {
		return false
	}
	defer op.release()
	info := op.query(&asyncInfo)
	if info == nil {
		return false
	}
	defer info.release()
	deadline := time.Now().Add(900 * time.Millisecond)
	for {
		var status int32
		if !info.call(7, uintptr(unsafe.Pointer(&status))) {
			return false
		}
		if status != 0 {
			return status == 1 && op.call(8, uintptr(result))
		}
		if time.Now().After(deadline) {
			info.call(9)
			return false
		}
		time.Sleep(8 * time.Millisecond)
	}
}
func (op *mediaCOM) awaitObject() *mediaCOM {
	var result *mediaCOM
	if !op.await(unsafe.Pointer(&result)) {
		return nil
	}
	return result
}

func mediaThumbnail(properties *mediaCOM) (string, string) {
	reference := properties.object(15)
	defer reference.release()
	stream := reference.object(6).awaitObject() // OpenReadAsync
	defer stream.release()
	random := stream.query(&randomStream)
	defer random.release()
	var size uint64
	if !random.call(6, uintptr(unsafe.Pointer(&size))) || size == 0 || size > 4<<20 {
		return "", ""
	}
	input := stream.query(&inputStream)
	if input == nil {
		return "", ""
	}
	defer input.release()
	factory := mediaFactory("Windows.Storage.Streams.DataReader", &readerFactory)
	defer factory.release()
	reader := factory.object(6, uintptr(unsafe.Pointer(input)))
	defer reader.release()
	var loaded uint32
	if !reader.object(29, uintptr(size)).await(unsafe.Pointer(&loaded)) || uint64(loaded) != size {
		return "", ""
	}
	raw := make([]byte, loaded)
	if !reader.call(14, uintptr(loaded), uintptr(unsafe.Pointer(&raw[0]))) {
		return "", ""
	}
	return mediaArtwork(raw)
}

// IMMDeviceEnumerator -> default multimedia render device -> IAudioEndpointVolume.
func mediaVolume(set *int) metricValue {
	var enumerator *mediaCOM
	hr, _, _ := mediaCreateInstance.Call(uintptr(unsafe.Pointer(&enumeratorClass)), 0, 1, uintptr(unsafe.Pointer(&enumeratorInterface)), uintptr(unsafe.Pointer(&enumerator)))
	if int32(hr) < 0 {
		return metricValue{}
	}
	defer enumerator.release()
	device := enumerator.object(4, 0, 1)
	defer device.release()
	endpoint := device.object(3, uintptr(unsafe.Pointer(&endpointVolume)), 23, 0)
	defer endpoint.release()
	if set != nil {
		if *set < 0 || *set > 100 {
			return metricValue{}
		}
		scalar := math.Float32bits(float32(*set) / 100)
		return metricValue{float64(*set), endpoint.call(7, uintptr(scalar), 0)}
	}
	var scalar float32
	if !endpoint.call(9, uintptr(unsafe.Pointer(&scalar))) {
		return metricValue{}
	}
	return metricValue{math.Round(float64(scalar) * 100), scalar >= 0 && scalar <= 1}
}
