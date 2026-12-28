//go:build android || ios || (!linux && !darwin && !windows)

package resource

import "os"

func packageFromFile(file *os.File, info os.FileInfo) (PackageSource, error) {
	return PackageSource{ReaderAt: file, Size: info.Size(), Closer: file}, nil
}
