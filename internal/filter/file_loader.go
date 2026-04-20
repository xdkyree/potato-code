package filter

import (
	"os"
)

// OSFileLoader implements FileLoader using the standard library.
type OSFileLoader struct{}

// NewOSFileLoader creates a new OS-based file loader.
func NewOSFileLoader() *OSFileLoader {
	return &OSFileLoader{}
}

// ReadFile reads the entire file from the filesystem.
func (l *OSFileLoader) ReadFile(path string) ([]byte, error) {
	return os.ReadFile(path)
}

