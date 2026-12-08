//go:build !windows

package library

// StorageForPath is unknown off Windows. The model library remains useful on
// the Linux agent without pretending that its filesystem has Windows facts.
func StorageForPath(string) StorageInfo {
	return StorageInfo{Kind: StorageUnknown, Bus: "unknown"}
}
