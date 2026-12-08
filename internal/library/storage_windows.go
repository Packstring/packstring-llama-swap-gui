//go:build windows

package library

import (
	"encoding/binary"
	"strings"
	"sync"

	"golang.org/x/sys/windows"
)

const (
	ioctlStorageQueryProperty  = 0x002D1400
	ioctlVolumeGetDiskExtents  = 0x00560000
	storageDeviceProperty      = 0
	storageSeekPenaltyProperty = 7
	propertyStandardQuery      = 0
	driveRemote                = 4
)

var storageCache = struct {
	sync.Mutex
	byVolume map[string]StorageInfo
}{byVolume: map[string]StorageInfo{}}

// StorageForPath classifies the volume once, then reuses that result for all
// models on the volume. Physical-disk queries are relatively expensive and
// model listings can contain hundreds of files.
func StorageForPath(path string) StorageInfo {
	if isNetworkPath(path) {
		return StorageInfo{Kind: StorageNetwork, Bus: "network", Network: true}
	}
	root := volumeRoot(path)
	if root == "" {
		return StorageInfo{Kind: StorageUnknown, Bus: "unknown"}
	}
	if driveType(root) == driveRemote {
		return cachedStorage(strings.ToLower(root), StorageInfo{Kind: StorageNetwork, Bus: "network", Volume: root, Network: true})
	}
	key := strings.ToLower(root)
	if got, ok := cachedStorageGet(key); ok {
		return got
	}
	info := queryVolume(root)
	info.Volume = root
	return cachedStorage(key, info)
}

func cachedStorageGet(key string) (StorageInfo, bool) {
	storageCache.Lock()
	defer storageCache.Unlock()
	got, ok := storageCache.byVolume[key]
	return got, ok
}

func cachedStorage(key string, info StorageInfo) StorageInfo {
	storageCache.Lock()
	defer storageCache.Unlock()
	if got, ok := storageCache.byVolume[key]; ok {
		return got
	}
	storageCache.byVolume[key] = info
	return info
}

func isNetworkPath(path string) bool {
	return strings.HasPrefix(path, `\\`) || strings.HasPrefix(path, `//`)
}

func volumeRoot(path string) string {
	in, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return ""
	}
	buf := make([]uint16, 32768)
	if err := windows.GetVolumePathName(in, &buf[0], uint32(len(buf))); err != nil {
		return ""
	}
	return windows.UTF16ToString(buf)
}

func driveType(root string) uint32 {
	p, err := windows.UTF16PtrFromString(root)
	if err != nil {
		return 0
	}
	return windows.GetDriveType(p)
}

func queryVolume(root string) StorageInfo {
	volume := `\\.\` + strings.TrimRight(root, `\`)
	h, err := openMetadata(volume)
	if err != nil {
		return StorageInfo{Kind: StorageUnknown, Bus: "unknown"}
	}
	defer windows.CloseHandle(h)
	extents, err := diskExtents(h)
	if err != nil || len(extents) != 1 {
		// Spanned and striped volumes have no single physical disk to report.
		return StorageInfo{Kind: StorageUnknown, Bus: "unknown"}
	}
	physical := `\\.\PhysicalDrive` + uintToString(extents[0])
	ph, err := openMetadata(physical)
	if err != nil {
		return StorageInfo{Kind: StorageUnknown, Bus: "unknown"}
	}
	defer windows.CloseHandle(ph)
	seekKnown, seekPenalty := seekPenalty(ph)
	bus, ok := busType(ph)
	if !ok {
		return ClassifyStorage(false, seekKnown, seekPenalty, 0)
	}
	return ClassifyStorage(false, seekKnown, seekPenalty, bus)
}

func openMetadata(path string) (windows.Handle, error) {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return 0, err
	}
	return windows.CreateFile(p, 0, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, nil, windows.OPEN_EXISTING, 0, 0)
}

func queryProperty(h windows.Handle, property uint32, size int) ([]byte, error) {
	query := make([]byte, 12)
	binary.LittleEndian.PutUint32(query[0:], property)
	binary.LittleEndian.PutUint32(query[4:], propertyStandardQuery)
	out := make([]byte, size)
	var returned uint32
	err := windows.DeviceIoControl(h, ioctlStorageQueryProperty, &query[0], uint32(len(query)), &out[0], uint32(len(out)), &returned, nil)
	if err != nil {
		return nil, err
	}
	return out[:returned], nil
}

func seekPenalty(h windows.Handle) (bool, bool) {
	b, err := queryProperty(h, storageSeekPenaltyProperty, 12)
	if err != nil || len(b) < 9 {
		return false, false
	}
	return true, b[8] != 0
}

func busType(h windows.Handle) (uint32, bool) {
	b, err := queryProperty(h, storageDeviceProperty, 4096)
	if err != nil || len(b) < 32 {
		return 0, false
	}
	// STORAGE_DEVICE_DESCRIPTOR.BusType follows the four offset fields.
	return uint32(b[28]), true
}

func diskExtents(h windows.Handle) ([]uint32, error) {
	for size := 32; size <= 1024*1024; size *= 2 {
		b := make([]byte, size)
		var returned uint32
		err := windows.DeviceIoControl(h, ioctlVolumeGetDiskExtents, nil, 0, &b[0], uint32(len(b)), &returned, nil)
		if err != nil {
			if err == windows.ERROR_MORE_DATA {
				continue
			}
			return nil, err
		}
		if returned < 4 {
			return nil, windows.ERROR_INVALID_DATA
		}
		n := int(binary.LittleEndian.Uint32(b[0:4]))
		if n < 1 || returned < uint32(8+24*n) {
			return nil, windows.ERROR_INVALID_DATA
		}
		out := make([]uint32, n)
		for i := range out {
			out[i] = binary.LittleEndian.Uint32(b[8+i*24:])
		}
		return out, nil
	}
	return nil, windows.ERROR_MORE_DATA
}

func uintToString(n uint32) string {
	if n == 0 {
		return "0"
	}
	var buf [10]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	return string(buf[i:])
}
