//go:build windows

// Real Mouse Tracker — reads raw mouse input system-wide (works while games
// have focus and lock the cursor), serves the visualiser on localhost and
// streams events to it with Server-Sent Events.
package main

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sync"
	"syscall"
	"unsafe"
)

//go:embed web.html
var page []byte

// ---------- event hub
type hub struct {
	mu   sync.Mutex
	subs map[chan []byte]struct{}
}

var h = &hub{subs: map[chan []byte]struct{}{}}

func (h *hub) send(v any) {
	b, _ := json.Marshal(v)
	h.mu.Lock()
	for c := range h.subs {
		select {
		case c <- b:
		default: // slow client: drop rather than block input thread
		}
	}
	h.mu.Unlock()
}

// ---------- Win32 raw input
var (
	user32                   = syscall.NewLazyDLL("user32.dll")
	kernel32                 = syscall.NewLazyDLL("kernel32.dll")
	pRegisterClassExW        = user32.NewProc("RegisterClassExW")
	pCreateWindowExW         = user32.NewProc("CreateWindowExW")
	pDefWindowProcW          = user32.NewProc("DefWindowProcW")
	pGetMessageW             = user32.NewProc("GetMessageW")
	pTranslateMessage        = user32.NewProc("TranslateMessage")
	pDispatchMessageW        = user32.NewProc("DispatchMessageW")
	pRegisterRawInputDevices = user32.NewProc("RegisterRawInputDevices")
	pGetRawInputData         = user32.NewProc("GetRawInputData")
	pGetModuleHandleW        = kernel32.NewProc("GetModuleHandleW")
)

const (
	wmInput        = 0x00FF
	ridevInputSink = 0x00000100
	ridInput       = 0x10000003
	rimTypeMouse   = 0
	hwndMessage    = ^uintptr(2) // HWND_MESSAGE = (HWND)-3
)

type wndClassEx struct {
	Size, Style                        uint32
	WndProc                            uintptr
	ClsExtra, WndExtra                 int32
	Instance, Icon, Cursor, Background uintptr
	MenuName, ClassName                *uint16
	IconSm                             uintptr
}

type rawInputDevice struct {
	UsagePage, Usage uint16
	Flags            uint32
	Target           uintptr
}

type rawInputHeader struct {
	Type, Size uint32
	Device     uintptr
	WParam     uintptr
}

type rawMouse struct {
	Flags        uint16
	_            uint16
	ButtonFlags  uint16
	ButtonData   int16
	RawButtons   uint32
	LastX, LastY int32
	Extra        uint32
}

type rawInput struct {
	Header rawInputHeader
	Mouse  rawMouse
}

type msg struct {
	Hwnd    uintptr
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	X, Y    int32
	_       uint32
}

var btnMap = []struct {
	flag uint16
	b    int
	down bool
}{
	{0x0001, 0, true}, {0x0002, 0, false},
	{0x0004, 2, true}, {0x0008, 2, false},
	{0x0010, 1, true}, {0x0020, 1, false},
	{0x0040, 3, true}, {0x0080, 3, false},
	{0x0100, 4, true}, {0x0200, 4, false},
}

func wndProc(hwnd uintptr, m uint32, wp, lp uintptr) uintptr {
	if m == wmInput {
		var ri rawInput
		size := uint32(unsafe.Sizeof(ri))
		pGetRawInputData.Call(lp, ridInput, uintptr(unsafe.Pointer(&ri)), uintptr(unsafe.Pointer(&size)), unsafe.Sizeof(ri.Header))
		if ri.Header.Type == rimTypeMouse {
			mm := ri.Mouse
			if mm.Flags&1 == 0 && (mm.LastX != 0 || mm.LastY != 0) { // relative motion
				h.send(map[string]any{"t": "m", "dx": mm.LastX, "dy": mm.LastY})
			}
			for _, b := range btnMap {
				if mm.ButtonFlags&b.flag != 0 {
					h.send(map[string]any{"t": "b", "b": b.b, "down": b.down})
				}
			}
			if mm.ButtonFlags&0x0400 != 0 {
				h.send(map[string]any{"t": "w", "dy": float64(mm.ButtonData) / 120})
			}
		}
	}
	r, _, _ := pDefWindowProcW.Call(hwnd, uintptr(m), wp, lp)
	return r
}

func rawInputLoop() {
	runtime.LockOSThread()
	inst, _, _ := pGetModuleHandleW.Call(0)
	cls, _ := syscall.UTF16PtrFromString("RealMouseTrackerRaw")
	wc := wndClassEx{WndProc: syscall.NewCallback(wndProc), Instance: inst, ClassName: cls}
	wc.Size = uint32(unsafe.Sizeof(wc))
	pRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))
	hwnd, _, _ := pCreateWindowExW.Call(0, uintptr(unsafe.Pointer(cls)), 0, 0, 0, 0, 0, 0, hwndMessage, 0, inst, 0)
	if hwnd == 0 {
		fmt.Println("ERROR: could not create input window")
		return
	}
	dev := rawInputDevice{UsagePage: 1, Usage: 2, Flags: ridevInputSink, Target: hwnd}
	if r, _, err := pRegisterRawInputDevices.Call(uintptr(unsafe.Pointer(&dev)), 1, unsafe.Sizeof(dev)); r == 0 {
		fmt.Println("ERROR: RegisterRawInputDevices failed:", err)
		return
	}
	var m msg
	for {
		r, _, _ := pGetMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(r) <= 0 {
			return
		}
		pTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
		pDispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
	}
}

// ---------- HTTP
func events(w http.ResponseWriter, r *http.Request) {
	fl, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", 500)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	c := make(chan []byte, 1024)
	h.mu.Lock()
	h.subs[c] = struct{}{}
	h.mu.Unlock()
	defer func() { h.mu.Lock(); delete(h.subs, c); h.mu.Unlock() }()
	fmt.Fprint(w, ": hi\n\n")
	fl.Flush()
	for {
		select {
		case <-r.Context().Done():
			return
		case b := <-c:
			fmt.Fprintf(w, "data: %s\n\n", b)
			// coalesce bursts (1000 Hz mice) into one flush
			for n := len(c); n > 0; n-- {
				fmt.Fprintf(w, "data: %s\n\n", <-c)
			}
			fl.Flush()
		}
	}
}

func main() {
	go rawInputLoop()
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write(page)
	})
	mux.HandleFunc("/events", events)
	// optional skins: put mouse.png / pad.png in the same folder as the .exe
	exeDir := "."
	if exe, err := os.Executable(); err == nil {
		exeDir = filepath.Dir(exe)
	}
	for _, name := range []string{"mouse.png", "pad.png"} {
		n := name
		mux.HandleFunc("/"+n, func(w http.ResponseWriter, r *http.Request) {
			http.ServeFile(w, r, filepath.Join(exeDir, n))
		})
	}

	ln, err := net.Listen("tcp", "127.0.0.1:8765")
	if err != nil {
		ln, err = net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			fmt.Println("ERROR:", err)
			fmt.Scanln()
			return
		}
	}
	url := "http://" + ln.Addr().String() + "/"
	fmt.Println("Real Mouse Tracker running.")
	fmt.Println("Visualiser:", url, " (add it as an OBS Browser Source, or keep the browser window on a second screen)")
	fmt.Println("Tip: put mouse.png (top-down photo of your mouse) and/or pad.png next to this .exe to use them as skins.")
	fmt.Println("Close this window to stop.")
	exec.Command("rundll32", "url.dll,FileProtocolHandler", url).Start()
	http.Serve(ln, mux)
}
