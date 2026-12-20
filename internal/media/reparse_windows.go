package media

import (
	"os"
	"syscall"
)

func reparse(fi os.FileInfo) bool {
	return fi.Sys().(*syscall.Win32FileAttributeData).FileAttributes&syscall.FILE_ATTRIBUTE_REPARSE_POINT != 0
}
