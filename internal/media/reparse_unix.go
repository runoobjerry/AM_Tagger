//go:build !windows

package media

import "os"

func reparse(os.FileInfo) bool { return false }
