package ui

import (
	"strconv"

	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	user32   = windows.NewLazySystemDLL("user32.dll")
	kernel32 = windows.NewLazySystemDLL("kernel32.dll")
	gdi32    = windows.NewLazySystemDLL("gdi32.dll")
	shell32  = windows.NewLazySystemDLL("shell32.dll")

	pRegisterClassExW       = user32.NewProc("RegisterClassExW")
	pUnregisterClassW       = user32.NewProc("UnregisterClassW")
	pCreateWindowExW        = user32.NewProc("CreateWindowExW")
	pDestroyWindow          = user32.NewProc("DestroyWindow")
	pDefWindowProcW         = user32.NewProc("DefWindowProcW")
	pGetMessageW            = user32.NewProc("GetMessageW")
	pTranslateMessage       = user32.NewProc("TranslateMessage")
	pDispatchMessageW       = user32.NewProc("DispatchMessageW")
	pPostQuitMessage        = user32.NewProc("PostQuitMessage")
	pPostMessageW           = user32.NewProc("PostMessageW")
	pSendMessageW           = user32.NewProc("SendMessageW")
	pShowWindow             = user32.NewProc("ShowWindow")
	pUpdateWindow           = user32.NewProc("UpdateWindow")
	pSetWindowTextW         = user32.NewProc("SetWindowTextW")
	pGetClientRect          = user32.NewProc("GetClientRect")
	pInvalidateRect         = user32.NewProc("InvalidateRect")
	pValidateRect           = user32.NewProc("ValidateRect")
	pBeginPaint             = user32.NewProc("BeginPaint")
	pEndPaint               = user32.NewProc("EndPaint")
	pSetTimer               = user32.NewProc("SetTimer")
	pKillTimer              = user32.NewProc("KillTimer")
	pLoadCursorW            = user32.NewProc("LoadCursorW")
	pLoadIconW              = user32.NewProc("LoadIconW")
	pExtractIconExW         = shell32.NewProc("ExtractIconExW")
	pGetModuleFileNameW     = kernel32.NewProc("GetModuleFileNameW")
	pSetCursor              = user32.NewProc("SetCursor")
	pGetKeyState            = user32.NewProc("GetKeyState")
	pGetKeyboardState       = user32.NewProc("GetKeyboardState")
	pToUnicodeEx            = user32.NewProc("ToUnicodeEx")
	pMapVirtualKeyW         = user32.NewProc("MapVirtualKeyW")
	pGetCursorPos           = user32.NewProc("GetCursorPos")
	pScreenToClient         = user32.NewProc("ScreenToClient")
	pSetCapture             = user32.NewProc("SetCapture")
	pReleaseCapture         = user32.NewProc("ReleaseCapture")
	pSetFocus               = user32.NewProc("SetFocus")
	pGetFocus               = user32.NewProc("GetFocus")
	pMessageBoxW            = user32.NewProc("MessageBoxW")
	pAdjustWindowRectEx     = user32.NewProc("AdjustWindowRectEx")
	pGetWindowLongPtrW      = user32.NewProc("GetWindowLongPtrW")
	pSetWindowLongPtrW      = user32.NewProc("SetWindowLongPtrW")
	pSetWindowPos           = user32.NewProc("SetWindowPos")
	pGetWindowRect          = user32.NewProc("GetWindowRect")
	pGetDpiForWindow        = user32.NewProc("GetDpiForWindow")
	pMonitorFromWindow      = user32.NewProc("MonitorFromWindow")
	pGetMonitorInfoW        = user32.NewProc("GetMonitorInfoW")
	pMapVirtualKeyW2        = user32.NewProc("MapVirtualKeyW")
	pGetSystemMetrics       = user32.NewProc("GetSystemMetrics")
	pIsZoomed               = user32.NewProc("IsZoomed")
	pGetModuleHandleW       = kernel32.NewProc("GetModuleHandleW")
	pSetProcessDpiAwareness = user32.NewProc("SetProcessDpiAwarenessContext")

	pOpenClipboard              = user32.NewProc("OpenClipboard")
	pCloseClipboard             = user32.NewProc("CloseClipboard")
	pEmptyClipboard             = user32.NewProc("EmptyClipboard")
	pGetClipboardData           = user32.NewProc("GetClipboardData")
	pSetClipboardData           = user32.NewProc("SetClipboardData")
	pIsClipboardFormatAvailable = user32.NewProc("IsClipboardFormatAvailable")

	pGlobalAlloc  = kernel32.NewProc("GlobalAlloc")
	pGlobalLock   = kernel32.NewProc("GlobalLock")
	pGlobalUnlock = kernel32.NewProc("GlobalUnlock")
	pGlobalFree   = kernel32.NewProc("GlobalFree")

	pShellExecuteW = shell32.NewProc("ShellExecuteW")

	pGetDC           = user32.NewProc("GetDC")
	pReleaseDC       = user32.NewProc("ReleaseDC")
	pGetDeviceCaps   = gdi32.NewProc("GetDeviceCaps")
	pCreateFontW     = gdi32.NewProc("CreateFontW")
	pDeleteObject    = gdi32.NewProc("DeleteObject")
	pSelectObject    = gdi32.NewProc("SelectObject")
	pSetBkMode       = gdi32.NewProc("SetBkMode")
	pSetTextColor    = gdi32.NewProc("SetTextColor")
	pGetTextMetricsW = gdi32.NewProc("GetTextMetricsW")
)

// Window styles
const (
	wsOverlapped       = 0x00000000
	wsPopup            = 0x80000000
	wsVisible          = 0x10000000
	wsCaption          = 0x00C00000
	wsSysMenu          = 0x00080000
	wsThickFrame       = 0x00040000
	wsMinimizeBox      = 0x00020000
	wsMaximizeBox      = 0x00010000
	wsChild            = 0x40000000
	wsOverlappedWindow = wsOverlapped | wsCaption | wsSysMenu | wsThickFrame | wsMinimizeBox | wsMaximizeBox
	wsClipChildren     = 0x02000000
)

// Window messages
const (
	wmDestroy       = 0x0002
	wmSize          = 0x0005
	wmClose         = 0x0010
	wmEraseBkgnd    = 0x0014
	wmSetFocus      = 0x0007
	wmKillFocus     = 0x0008
	wmPaint         = 0x000F
	wmTimer         = 0x0113
	wmKeyDown       = 0x0100
	wmKeyUp         = 0x0101
	wmChar          = 0x0102
	wmSysKeyDown    = 0x0104
	wmSysKeyUp      = 0x0105
	wmSysChar       = 0x0106
	wmMouseMove     = 0x0200
	wmLButtonDown   = 0x0201
	wmLButtonUp     = 0x0202
	wmLButtonDblClk = 0x0203
	wmRButtonDown   = 0x0204
	wmRButtonUp     = 0x0205
	wmMButtonDown   = 0x0207
	wmMButtonUp     = 0x0208
	wmMouseWheel    = 0x020A
	wmMouseHWheel   = 0x020E
	wmSetCursor     = 0x0020
	wmGetMinMaxInfo = 0x0024
	wmNCCreate      = 0x0081
	wmNCCalcSize    = 0x0083
	wmNCHitTest     = 0x0084
	wmDPICHanged    = 0x02E0
	wmUnichar       = 0x0109
	wmAppPty        = 0x8001 // WM_APP + 1
	wmSizing        = 0x0214
)

const (
	vkBack       = 0x08
	vkTab        = 0x09
	vkReturn     = 0x0D
	vkShift      = 0x10
	vkControl    = 0x11
	vkMenu       = 0x12
	vkPause      = 0x13
	vkCapital    = 0x14
	vkEscape     = 0x1B
	vkSpace      = 0x20
	vkPrior      = 0x21
	vkNext       = 0x22
	vkEnd        = 0x23
	vkHome       = 0x24
	vkLeft       = 0x25
	vkUp         = 0x26
	vkRight      = 0x27
	vkDown       = 0x28
	vkSelect     = 0x29
	vkPrint      = 0x2A
	vkExecute    = 0x2B
	vkSnapshot   = 0x2C
	vkInsert     = 0x2D
	vkDelete     = 0x2E
	vkHelp       = 0x2F
	vkLWin       = 0x5B
	vkRWin       = 0x5C
	vkNumPad0    = 0x60
	vkNumPad1    = 0x61
	vkNumPad2    = 0x62
	vkNumPad3    = 0x63
	vkNumPad4    = 0x64
	vkNumPad5    = 0x65
	vkNumPad6    = 0x66
	vkNumPad7    = 0x67
	vkNumPad8    = 0x68
	vkNumPad9    = 0x69
	vkMultiply   = 0x6A
	vkAdd        = 0x6B
	vkSeparator  = 0x6C
	vkSubtract   = 0x6D
	vkDecimal    = 0x6E
	vkDivide     = 0x6F
	vkF1         = 0x70
	vkF24        = 0x87
	vkNumLock    = 0x90
	vkScroll     = 0x91
	vkProcessKey = 0xE5
	vkOEMClear   = 0xFE
)

type msgStruct struct {
	hwnd    uintptr
	message uint32
	wParam  uintptr
	lParam  uintptr
	time    uint32
	ptx     int32
	pty     int32
	private uint32
}

type rect struct{ left, top, right, bottom int32 }

type point struct{ x, y int32 }

type monitorInfo struct {
	cbSize    uint32
	rcMonitor rect
	rcWork    rect
	dwFlags   uint32
}

// hit-test results (WM_NCHITTEST)
const (
	htClient      = 1
	htCaption     = 2
	htLeft        = 10
	htRight       = 11
	htTop         = 12
	htTopLeft     = 13
	htTopRight    = 14
	htBottom      = 15
	htBottomLeft  = 16
	htBottomRight = 17
)

type wndClassExW struct {
	cbSize        uint32
	style         uint32
	lpfnWndProc   uintptr
	cbClsExtra    int32
	cbWndExtra    int32
	hInstance     uintptr
	hIcon         uintptr
	hCursor       uintptr
	hbrBackground uintptr
	lpszMenuName  *uint16
	lpszClassName *uint16
	hIconSm       uintptr
}

func u16(s string) *uint16 {
	p, err := windows.UTF16PtrFromString(s)
	if err != nil {
		return nil
	}
	return p
}

func loWord(v uintptr) int { return int(int16(uint16(v & 0xFFFF))) }
func hiWord(v uintptr) int { return int(int16(uint16((v >> 16) & 0xFFFF))) }

func getKeyState(vk int) bool {
	r, _, _ := pGetKeyState.Call(uintptr(vk))
	return int16(uint16(r)) < 0
}

func getKeyStateRaw(vk int) uint16 {
	r, _, _ := pGetKeyState.Call(uintptr(vk))
	return uint16(r)
}

// clipboard functions

const cfUnicodeText = 13

// clipboardRead returns the clipboard text as UTF-8, or "".
func clipboardRead() string {
	r, _, _ := pIsClipboardFormatAvailable.Call(cfUnicodeText)
	if r == 0 {
		return ""
	}
	r, _, _ = pOpenClipboard.Call(0)
	if r == 0 {
		return ""
	}
	defer pCloseClipboard.Call()
	h, _, _ := pGetClipboardData.Call(cfUnicodeText)
	if h == 0 {
		return ""
	}
	p, _, _ := pGlobalLock.Call(h)
	if p == 0 {
		return ""
	}
	defer pGlobalUnlock.Call(h)
	n := 0
	const maxClipboardChars = 1 << 22
	for n < maxClipboardChars && *(*uint16)(unsafe.Pointer(p + uintptr(n*2))) != 0 {
		n++
	}
	u := unsafe.Slice((*uint16)(unsafe.Pointer(p)), n)
	return windows.UTF16ToString(u)
}

// clipboardWrite replaces the clipboard contents with text.
func clipboardWrite(text string) bool {
	r, _, _ := pOpenClipboard.Call(0)
	if r == 0 {
		return false
	}
	defer pCloseClipboard.Call()
	pEmptyClipboard.Call()
	u, _ := windows.UTF16FromString(text) // includes trailing NUL
	size := uintptr(len(u) * 2)
	h, _, _ := pGlobalAlloc.Call(0x0042, size) // GMEM_MOVEABLE | GMEM_ZEROINIT
	if h == 0 {
		return false
	}
	p, _, _ := pGlobalLock.Call(h)
	if p == 0 {
		pGlobalFree.Call(h)
		return false
	}
	copy(unsafe.Slice((*uint16)(unsafe.Pointer(p)), len(u)), u)
	pGlobalUnlock.Call(h)
	res, _, _ := pSetClipboardData.Call(cfUnicodeText, h)
	if res == 0 {
		pGlobalFree.Call(h)
		return false
	}
	return true
}

func messageBox(hwnd uintptr, text, title string) {
	pMessageBoxW.Call(hwnd, uintptr(unsafe.Pointer(u16(text))), uintptr(unsafe.Pointer(u16(title))), 0x00000040)
}

func shellOpen(target string) {
	pShellExecuteW.Call(0, uintptr(unsafe.Pointer(u16("open"))), uintptr(unsafe.Pointer(u16(target))), 0, 0, 1)
}

func itoa(v int) string { return strconv.Itoa(v) }
