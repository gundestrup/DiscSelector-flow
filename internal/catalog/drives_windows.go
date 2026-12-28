package catalog

import "syscall"

// drives lists the drive letters in use, without waking the drives up.
func drives() []string {
	bits, _, _ := syscall.NewLazyDLL("kernel32.dll").NewProc("GetLogicalDrives").Call()
	var out []string
	for i := range 26 {
		if bits&(1<<i) != 0 {
			out = append(out, string(rune('A'+i))+`:\`)
		}
	}
	return out
}
