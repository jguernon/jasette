//go:build windows

package main

import (
	"fmt"
	"os"
)

// lockFile (Windows): the file is created exclusively, kept open, and
// removed on exit. A file left by a crash is removed and taken over.
func lockFile(path string) (func(), error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0o600)
	if err != nil {
		// A file left by a crash: try once to remove it (fails while
		// another process holds it open, since Windows forbids deleting
		// an open file without FILE_SHARE_DELETE).
		if os.Remove(path) == nil {
			f, err = os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0o600)
		}
		if err != nil {
			return nil, fmt.Errorf("déjà verrouillé : %w", err)
		}
	}
	_, _ = fmt.Fprintf(f, "%d\n", os.Getpid())
	return func() {
		_ = f.Close()
		_ = os.Remove(path)
	}, nil
}
