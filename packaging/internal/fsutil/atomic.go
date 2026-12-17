package fsutil

import (
	"crypto/rand"
	"encoding/hex"
	"os"
)

// WriteFileAtomic writes data to a sibling temp file and renames it into place,
// removing the temp file on failure.
func WriteFileAtomic(path string, data []byte, mode os.FileMode) error {
	var random [8]byte
	if _, err := rand.Read(random[:]); err != nil {
		return err
	}
	tmp := path + ".tmp." + hex.EncodeToString(random[:])
	file, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
	if err != nil {
		return err
	}
	cleanup := func() {
		_ = os.Remove(tmp)
	}
	if _, err := file.Write(data); err != nil {
		_ = file.Close()
		cleanup()
		return err
	}
	if err := file.Close(); err != nil {
		cleanup()
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		cleanup()
		return err
	}
	return nil
}
