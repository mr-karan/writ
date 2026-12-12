//go:build !linux && !darwin

package tofu

import (
	"os"
	"path/filepath"
)

func directoryPath(f *os.File) (string, error) { return filepath.Abs(f.Name()) }
