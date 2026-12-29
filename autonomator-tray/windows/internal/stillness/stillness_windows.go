package stillness

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

const clientAreaAnimation = 0x1042

var systemParameters = windows.NewLazySystemDLL("user32.dll").NewProc("SystemParametersInfoW")

func Preferred() bool {
	animates := int32(1)
	asked, _, _ := systemParameters.Call(clientAreaAnimation, 0, uintptr(unsafe.Pointer(&animates)), 0)
	return asked != 0 && animates == 0
}
