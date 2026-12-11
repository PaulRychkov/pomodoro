//go:build windows

package activity

import (
	"errors"
	"runtime"
	"syscall"
	"time"
	"unsafe"
)

const (
	coinitMultithreaded = 0x0
	clsctxAll           = 0x17
	deviceStateActive   = 0x1
	flowRender          = 0
	flowCapture         = 1
	sessionStateActive  = 1
	audioPoll           = 40 * time.Millisecond
	audioRescan         = 3 * time.Second
	audioRetry          = time.Minute

	methodQueryInterface      = 0
	methodRelease             = 2
	methodEnumAudioEndpoints  = 3
	methodCollectionCount     = 3
	methodCollectionItem      = 4
	methodDeviceActivate      = 3
	methodGetSessionEnumerate = 5
	methodSessionCount        = 3
	methodSessionAt           = 4
	methodSessionState        = 3
	methodSessionProcessID    = 14
	methodMeterPeak           = 3
)

type comGUID struct {
	Data1 uint32
	Data2 uint16
	Data3 uint16
	Data4 [8]byte
}

var (
	ole32                = syscall.NewLazyDLL("ole32.dll")
	procCoInitializeEx   = ole32.NewProc("CoInitializeEx")
	procCoUninitialize   = ole32.NewProc("CoUninitialize")
	procCoCreateInstance = ole32.NewProc("CoCreateInstance")

	clsidMMDeviceEnumerator   = comGUID{0xBCDE0395, 0xE52F, 0x467C, [8]byte{0x8E, 0x3D, 0xC4, 0x57, 0x92, 0x91, 0x69, 0x2E}}
	iidIMMDeviceEnumerator    = comGUID{0xA95664D2, 0x9614, 0x4F35, [8]byte{0xA7, 0x46, 0xDE, 0x8D, 0xB6, 0x36, 0x17, 0xE6}}
	iidIAudioSessionManager2  = comGUID{0x77AA99A0, 0x1BD6, 0x484F, [8]byte{0x8B, 0xC7, 0x2C, 0x65, 0x4C, 0x9A, 0x9B, 0x6F}}
	iidIAudioSessionControl2  = comGUID{0xBFB7FF88, 0x7239, 0x4FC9, [8]byte{0x8F, 0xA2, 0x07, 0xC9, 0x50, 0xBE, 0x9C, 0x6D}}
	iidIAudioMeterInformation = comGUID{0xC02216F6, 0x8C67, 0x4B5B, [8]byte{0x9D, 0x00, 0xD0, 0x08, 0xE7, 0x3E, 0x00, 0x64}}
)

type comObject struct {
	vtbl *[32]uintptr
}

func (o *comObject) call(method int, args ...uintptr) bool {
	all := append([]uintptr{uintptr(unsafe.Pointer(o))}, args...)
	hr, _, _ := syscall.SyscallN(o.vtbl[method], all...)
	return int32(hr) >= 0
}

func (o *comObject) release() {
	if o != nil {
		o.call(methodRelease)
	}
}

func (o *comObject) query(iid *comGUID) *comObject {
	var out *comObject
	if !o.call(methodQueryInterface, uintptr(unsafe.Pointer(iid)), uintptr(unsafe.Pointer(&out))) {
		return nil
	}
	return out
}

type meteredSession struct {
	control *comObject
	meter   *comObject
	pid     uint32
	capture bool
}

type audioProbe struct {
	enumerator *comObject
	sessions   []meteredSession
}

func newAudioProbe() (*audioProbe, error) {
	var enum *comObject
	hr, _, _ := procCoCreateInstance.Call(
		uintptr(unsafe.Pointer(&clsidMMDeviceEnumerator)), 0, clsctxAll,
		uintptr(unsafe.Pointer(&iidIMMDeviceEnumerator)), uintptr(unsafe.Pointer(&enum)))
	if int32(hr) < 0 || enum == nil {
		return nil, errors.New("audio device enumerator unavailable")
	}
	return &audioProbe{enumerator: enum}, nil
}

func (p *audioProbe) close() {
	p.drop()
	p.enumerator.release()
	p.enumerator = nil
}

func (p *audioProbe) drop() {
	for _, s := range p.sessions {
		s.meter.release()
		s.control.release()
	}
	p.sessions = nil
}

func (p *audioProbe) rescan() {
	p.drop()
	for _, flow := range []uintptr{flowRender, flowCapture} {
		var devices *comObject
		if !p.enumerator.call(methodEnumAudioEndpoints, flow, deviceStateActive, uintptr(unsafe.Pointer(&devices))) || devices == nil {
			continue
		}
		var count uint32
		if devices.call(methodCollectionCount, uintptr(unsafe.Pointer(&count))) {
			for i := uint32(0); i < count; i++ {
				var device *comObject
				if !devices.call(methodCollectionItem, uintptr(i), uintptr(unsafe.Pointer(&device))) || device == nil {
					continue
				}
				p.collect(device, flow == flowCapture)
				device.release()
			}
		}
		devices.release()
	}
}

func (p *audioProbe) collect(device *comObject, capture bool) {
	var manager *comObject
	if !device.call(methodDeviceActivate, uintptr(unsafe.Pointer(&iidIAudioSessionManager2)), clsctxAll, 0, uintptr(unsafe.Pointer(&manager))) || manager == nil {
		return
	}
	defer manager.release()
	var list *comObject
	if !manager.call(methodGetSessionEnumerate, uintptr(unsafe.Pointer(&list))) || list == nil {
		return
	}
	defer list.release()
	var count int32
	if !list.call(methodSessionCount, uintptr(unsafe.Pointer(&count))) {
		return
	}
	for i := int32(0); i < count; i++ {
		var control *comObject
		if !list.call(methodSessionAt, uintptr(i), uintptr(unsafe.Pointer(&control))) || control == nil {
			continue
		}
		var pid uint32
		if c2 := control.query(&iidIAudioSessionControl2); c2 != nil {
			c2.call(methodSessionProcessID, uintptr(unsafe.Pointer(&pid)))
			c2.release()
		}
		meter := control.query(&iidIAudioMeterInformation)
		if pid == 0 || meter == nil {
			meter.release()
			control.release()
			continue
		}
		p.sessions = append(p.sessions, meteredSession{control: control, meter: meter, pid: pid, capture: capture})
	}
}

func (p *audioProbe) read(app func(uint32) string) []AudioSession {
	out := make([]AudioSession, 0, len(p.sessions))
	for _, s := range p.sessions {
		var state int32
		if !s.control.call(methodSessionState, uintptr(unsafe.Pointer(&state))) {
			continue
		}
		var peak float32
		s.meter.call(methodMeterPeak, uintptr(unsafe.Pointer(&peak)))
		out = append(out, AudioSession{PID: s.pid, App: app(s.pid), Capture: s.capture, Active: state == sessionStateActive, Peak: peak})
	}
	return out
}

func watchAudio(detector *CallDetector, app func(uint32) string) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if hr, _, _ := procCoInitializeEx.Call(0, coinitMultithreaded); int32(hr) < 0 {
		return
	}
	defer procCoUninitialize.Call()
	for {
		probe, err := newAudioProbe()
		if err != nil {
			time.Sleep(audioRetry)
			continue
		}
		runAudioProbe(probe, detector, app)
		probe.close()
	}
}

func runAudioProbe(probe *audioProbe, detector *CallDetector, app func(uint32) string) {
	ticker := time.NewTicker(audioPoll)
	defer ticker.Stop()
	var scanned time.Time
	for now := range ticker.C {
		if now.Sub(scanned) >= audioRescan {
			probe.rescan()
			scanned = now
		}
		detector.Observe(now, probe.read(app))
	}
}
