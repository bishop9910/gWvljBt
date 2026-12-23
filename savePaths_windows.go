package main

import (
	"golang.org/x/sys/windows"
	"sync"
)

var saveRootsOnce sync.Once
var saveRoots []string

// Known folders respect Windows folder redirection, including moved Documents.
func windowsSaveRoots() []string {
	saveRootsOnce.Do(func() {
		for _, id := range []*windows.KNOWNFOLDERID{windows.FOLDERID_RoamingAppData, windows.FOLDERID_LocalAppData, windows.FOLDERID_LocalAppDataLow, windows.FOLDERID_Documents, windows.FOLDERID_SavedGames} {
			if path, err := windows.KnownFolderPath(id, 0); err == nil {
				saveRoots = append(saveRoots, path)
			}
		}
	})
	return saveRoots
}
