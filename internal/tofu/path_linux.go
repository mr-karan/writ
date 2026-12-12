package tofu

import (
	"os"
	"strconv"
)

func directoryPath(f *os.File) (string, error) {
	return os.Readlink("/proc/self/fd/" + strconv.Itoa(int(f.Fd())))
}
