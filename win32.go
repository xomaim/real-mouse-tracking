//go:build windows

package main

import (
	"syscall"
	"unsafe"
)

var (
	user32   = syscall.NewLazyDLL("user32.dll")
	gdi32    = syscall.NewLazyDLL("gdi32.dll")
	kernel32 = syscall.NewLazyDLL("kernel32.dll")
	winmm    = syscall.NewLazyDLL("winmm.dll")

	pRegisterClassExW        = user32.NewProc("RegisterClassExW")
	pCreateWindowExW         = user32.NewProc("CreateWindowExW")
	pDefWindowProcW          = user32.NewProc("DefWindowProcW")
	pPeekMessageW            = user32.NewProc("PeekMessageW")
	pTranslateMessage        = user32.NewProc("TranslateMessage")
	pDispatchMessageW        = user32.NewProc("DispatchMessageW")
	pPostQuitMessage         = user32.NewProc("PostQuitMessage")
	pRegisterRawInputDevices = user32.NewProc("RegisterRawInputDevices")
	pGetRawInputData         = user32.NewProc("GetRawInputData")
	pShowWindow              = user32.NewProc("ShowWindow")
	pSetWindowPos            = user32.NewProc("SetWindowPos")
	pGetWindowRect           = user32.NewProc("GetWindowRect")
	pUpdateLayeredWindow     = user32.NewProc("UpdateLayeredWindow")
	pGetDC                   = user32.NewProc("GetDC")
	pReleaseDC               = user32.NewProc("ReleaseDC")
	pGetSystemMetrics        = user32.NewProc("GetSystemMetrics")
	pLoadCursorW             = user32.NewProc("LoadCursorW")
	pCreatePopupMenu         = user32.NewProc("CreatePopupMenu")
	pAppendMenuW             = user32.NewProc("AppendMenuW")
	pTrackPopupMenu          = user32.NewProc("TrackPopupMenu")
	pDestroyMenu             = user32.NewProc("DestroyMenu")
	pGetCursorPos            = user32.NewProc("GetCursorPos")
	pSetForegroundWindow     = user32.NewProc("SetForegroundWindow")
	pSetProcessDPIAware      = user32.NewProc("SetProcessDPIAware")
	pMsgWaitForMultipleObj   = user32.NewProc("MsgWaitForMultipleObjects")
	pIsIconic                = user32.NewProc("IsIconic")
	pDestroyWindow           = user32.NewProc("DestroyWindow")

	pCreateCompatibleDC = gdi32.NewProc("CreateCompatibleDC")
	pCreateDIBSection   = gdi32.NewProc("CreateDIBSection")
	pSelectObject       = gdi32.NewProc("SelectObject")
	pDeleteObject       = gdi32.NewProc("DeleteObject")
	pCreateFontW        = gdi32.NewProc("CreateFontW")
	pSetTextColor       = gdi32.NewProc("SetTextColor")
	pSetBkMode          = gdi32.NewProc("SetBkMode")
	pTextOutW           = gdi32.NewProc("TextOutW")
	pGdiFlush           = gdi32.NewProc("GdiFlush")
	pShellExecuteW      = syscall.NewLazyDLL("shell32.dll").NewProc("ShellExecuteW")

	pGetModuleHandleW = kernel32.NewProc("GetModuleHandleW")
	pTimeBeginPeriod  = winmm.NewProc("timeBeginPeriod")
)

const (
	wmDestroy      = 0x0002
	wmClose        = 0x0010
	wmQuit         = 0x0012
	wmContextMenu  = 0x007B
	wmNcHitTest    = 0x0084
	wmInput        = 0x00FF
	wmKeyDown      = 0x0100
	wmExitSizeMove = 0x0232
	htCaption      = 2
	ridevInputSink = 0x00000100
	ridInput       = 0x10000003
	rimTypeMouse   = 0
	wsPopup        = 0x80000000
	wsMinimizeBox  = 0x00020000
	wsSysMenu      = 0x00080000
	wsExLayered    = 0x00080000
	wsExAppWindow  = 0x00040000
	ulwAlpha       = 2
	swpNoSize      = 0x0001
	swpNoMove      = 0x0002
	swpNoZOrder    = 0x0004
	swpNoActivate  = 0x0010
	mfString       = 0x0000
	mfGrayed       = 0x0001
	mfChecked      = 0x0008
	mfPopup        = 0x0010
	mfSeparator    = 0x0800
	tpmReturnCmd   = 0x0100
	tpmRightButton = 0x0002
	pmRemove       = 0x0001
	qsAllInput     = 0x04FF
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

type winMsg struct {
	Hwnd    uintptr
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	X, Y    int32
	_       uint32
}

type point struct{ X, Y int32 }
type size struct{ CX, CY int32 }
type rect struct{ L, T, R, B int32 }

type blendFunc struct{ Op, Flags, Alpha, Format byte }

type bitmapInfo struct {
	Size          uint32
	Width, Height int32
	Planes, Bits  uint16
	Compression   uint32
	SizeImage     uint32
	XPPM, YPPM    int32
	ClrUsed       uint32
	ClrImportant  uint32
	Colors        uint32
}

func u16(s string) *uint16 { p, _ := syscall.UTF16PtrFromString(s); return p }

func ptr[T any](v *T) uintptr { return uintptr(unsafe.Pointer(v)) }

func syscallCallback(fn func(uintptr, uint32, uintptr, uintptr) uintptr) uintptr {
	return syscall.NewCallback(fn)
}

const (
	wmChar      = 0x0102
	wmNcLDblClk = 0x00A3
)

const rimTypeKeyboard = 1

type rawKeyboard struct {
	MakeCode, Flags, Reserved, VKey uint16
	Message                         uint32
	Extra                           uint32
}
