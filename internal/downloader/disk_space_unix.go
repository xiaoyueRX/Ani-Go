//go:build !windows

package downloader

import (
	"fmt"

	"golang.org/x/sys/unix"
)

func getFreeDiskSpace(path string) (uint64, error) {
	freeBytes, _, err := getDiskSpaceStats(path)
	return freeBytes, err
}

func getDiskSpaceStats(path string) (freeBytes, totalBytes uint64, err error) {
	var stat unix.Statfs_t
	if err = unix.Statfs(path, &stat); err != nil {
		return 0, 0, err
	}
	if stat.Bsize <= 0 {
		return 0, 0, fmt.Errorf("无效的文件系统块大小: %d", stat.Bsize)
	}
	blockSize := uint64(stat.Bsize)
	// Bavail 是非特权用户可分配的空闲块数
	return stat.Bavail * blockSize, stat.Blocks * blockSize, nil
}
