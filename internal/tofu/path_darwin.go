package tofu

import (
	"os"
	"runtime"
	"unsafe"

	"golang.org/x/sys/unix"
)

// F_GETPATH follows the open directory even when its parent moved. The
// buffer is on the heap, which the collector doesn't move, so its address
// stays valid through the call.
func directoryPath(f *os.File) (string, error) {
	buf := make([]byte, unix.PathMax)
	_, err := unix.FcntlInt(f.Fd(), unix.F_GETPATH, int(uintptr(unsafe.Pointer(&buf[0]))))
	runtime.KeepAlive(buf)
	if err != nil {
		return "", err
	}
	return unix.ByteSliceToString(buf), nil
}
