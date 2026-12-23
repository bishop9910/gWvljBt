package main

import (
	"errors"
	"unsafe"

	"golang.org/x/sys/windows"
)

type gameProcess struct {
	PID     uint32
	Parent  uint32
	Created uint64
	Path    string
}

// Windows process identities include creation time, so a recycled PID cannot keep
// an unrelated game session alive. Query failures are retried by the monitor.
func processSnapshot() (map[uint32]gameProcess, error) {
	h, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil, err
	}
	defer windows.CloseHandle(h)
	result := map[uint32]gameProcess{}
	entry := windows.ProcessEntry32{Size: uint32(unsafe.Sizeof(windows.ProcessEntry32{}))}
	for err = windows.Process32First(h, &entry); err == nil; err = windows.Process32Next(h, &entry) {
		p := gameProcess{PID: entry.ProcessID, Parent: entry.ParentProcessID}
		proc, e := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, p.PID)
		if e == nil {
			var created, exit, kernel, user windows.Filetime
			if windows.GetProcessTimes(proc, &created, &exit, &kernel, &user) == nil {
				p.Created = uint64(created.HighDateTime)<<32 | uint64(created.LowDateTime)
			}
			buffer := make([]uint16, 32768)
			size := uint32(len(buffer))
			if windows.QueryFullProcessImageName(proc, 0, &buffer[0], &size) == nil {
				p.Path = windows.UTF16ToString(buffer[:size])
			}
			_ = windows.CloseHandle(proc)
		}
		result[p.PID] = p
	}
	if !errors.Is(err, windows.ERROR_NO_MORE_FILES) {
		return nil, err
	}
	return result, nil
}
