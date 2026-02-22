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

// MockFileLoader implements FileLoader for testing.
type MockFileLoader struct {
	Data  map[string][]byte // Map of file paths to content
	Error error             // Error to return (if set)
}

// NewMockFileLoader creates a mock file loader for tests.
func NewMockFileLoader(data map[string][]byte) *MockFileLoader {
	return &MockFileLoader{
		Data: data,
	}
}

// ReadFile returns predefined content or error for testing.
func (m *MockFileLoader) ReadFile(path string) ([]byte, error) {
	if m.Error != nil {
		return nil, m.Error
	}
	if data, ok := m.Data[path]; ok {
		return data, nil
	}
	return nil, os.ErrNotExist
}
