//go:build windows

package gallery

import "golang.org/x/sys/windows"

func candidateRoots() []string {
	mask, err := windows.GetLogicalDrives()
	if err != nil {
		return nil
	}

	roots := make([]string, 0, 8)
	for i := 0; i < 26; i++ {
		if mask&(1<<uint(i)) == 0 {
			continue
		}
		root := string(rune('A'+i)) + ":\\"
		ptr, err := windows.UTF16PtrFromString(root)
		if err != nil {
			continue
		}
		if windows.GetDriveType(ptr) != windows.DRIVE_REMOVABLE {
			continue
		}
		roots = append(roots, root)
	}
	return roots
}
