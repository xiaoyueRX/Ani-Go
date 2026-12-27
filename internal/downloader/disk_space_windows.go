//go:build windows

package downloader

import (
	"golang.org/x/sys/windows"
)

func getFreeDiskSpace(path string) (uint64, error) {
	freeBytes, _, err := getDiskSpaceStats(path)
	return freeBytes, err
}

func getDiskSpaceStats(path string) (freeBytes, totalBytes uint64, err error) {
	pathPtr, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return 0, 0, err
	}
	var freeBytesAvailable, total, totalFreeBytes uint64
	err = windows.GetDiskFreeSpaceEx(pathPtr, &freeBytesAvailable, &total, &totalFreeBytes)
	if err != nil {
		return 0, 0, err
	}
	return freeBytesAvailable, total, nil
}
