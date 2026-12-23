package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"gWvljBt/data"
	"github.com/wailsapp/wails/v3/pkg/application"
)

type SaveService struct {
	store *data.Store
	root  string
	mu    sync.Mutex
	play  *PlayService
}

type SaveCandidate struct {
	Path   string `json:"path"`
	Reason string `json:"reason"`
}
type BackupResult struct {
	Backup    *data.SaveBackup `json:"backup"`
	Unchanged bool             `json:"unchanged"`
}

func NewSaveService(store *data.Store, root string) *SaveService {
	return &SaveService{store: store, root: root}
}

func (s *SaveService) Locations(gameID uint) ([]data.SaveLocation, error) {
	var g data.Game
	if err := s.store.DB.First(&g, gameID).Error; err != nil {
		return nil, err
	}
	locations := []data.SaveLocation{}
	err := s.store.DB.Where("game_id = ?", gameID).Order("id").Find(&locations).Error
	return locations, err
}

func pathWithin(path, root string) bool {
	if root == "" {
		return false
	}
	rel, err := filepath.Rel(strings.ToLower(filepath.Clean(root)), strings.ToLower(filepath.Clean(path)))
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func (s *SaveService) validateLocation(g data.Game, path string, missing bool) (string, error) {
	clean, err := data.PlainDirectory(strings.TrimSpace(path), missing)
	if err != nil {
		return "", err
	}
	home, _ := os.UserHomeDir()
	// Never back up whole drives, profile/system roots, app data, or the whole game.
	protected := []string{filepath.VolumeName(clean) + string(filepath.Separator), home, os.Getenv("APPDATA"), os.Getenv("LOCALAPPDATA"), os.Getenv("SystemRoot"), os.Getenv("ProgramFiles"), os.Getenv("ProgramFiles(x86)"), filepath.Join(home, "Documents"), g.FolderPath, filepath.Dir(s.root)}
	protected = append(protected, windowsSaveRoots()...)
	for _, root := range protected {
		if root != "" && pathWithin(root, clean) {
			return "", fmt.Errorf("请选择具体存档子目录，不能选择整个游戏、系统或用户目录：%s", clean)
		}
	}
	if pathWithin(clean, filepath.Dir(s.root)) {
		return "", fmt.Errorf("不能把管理器的数据目录作为游戏存档")
	}
	return clean, nil
}

func (s *SaveService) AddLocation(gameID uint, path string) (data.SaveLocation, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.play != nil {
		if err := s.play.ensureStopped(gameID); err != nil {
			return data.SaveLocation{}, err
		}
	}
	var g data.Game
	var location data.SaveLocation
	if err := s.store.DB.First(&g, gameID).Error; err != nil {
		return location, err
	}
	clean, err := s.validateLocation(g, path, false)
	if err != nil {
		return location, err
	}
	locations, err := s.Locations(gameID)
	if err != nil {
		return location, err
	}
	if len(locations) >= 8 {
		return location, fmt.Errorf("每个游戏最多登记 8 个存档目录")
	}
	for _, existing := range locations {
		if strings.EqualFold(existing.Path, clean) {
			return existing, nil
		}
		if pathWithin(existing.Path, clean) || pathWithin(clean, existing.Path) {
			return location, fmt.Errorf("存档目录不能相互包含")
		}
	}
	location = data.SaveLocation{GameID: gameID, Path: clean}
	err = s.store.DB.Create(&location).Error
	if err == nil {
		s.changed(gameID)
	}
	return location, err
}

func (s *SaveService) RemoveLocation(gameID, id uint) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.play != nil {
		if err := s.play.ensureStopped(gameID); err != nil {
			return err
		}
	}
	err := s.store.DB.Where("game_id = ? AND id = ?", gameID, id).Delete(&data.SaveLocation{}).Error
	if err == nil {
		s.changed(gameID)
	}
	return err
}

func (s *SaveService) PickLocation() (string, error) {
	app := application.Get()
	if app == nil {
		return "", fmt.Errorf("应用未就绪")
	}
	return app.Dialog.OpenFile().SetTitle("选择实际存档文件夹（不要选择整个游戏目录）").CanChooseFiles(false).CanChooseDirectories(true).PromptForSingleSelection()
}

func searchName(value string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return unicode.ToLower(r)
		}
		return -1
	}, value)
}

// Suggestions are never registered or backed up until the player confirms them.
func (s *SaveService) Candidates(gameID uint) ([]SaveCandidate, error) {
	var g data.Game
	if err := s.store.DB.First(&g, gameID).Error; err != nil {
		return nil, err
	}
	result := []SaveCandidate{}
	seen := map[string]bool{}
	add := func(path, reason string) {
		clean, err := s.validateLocation(g, path, false)
		if err == nil && !seen[strings.ToLower(clean)] {
			seen[strings.ToLower(clean)] = true
			result = append(result, SaveCandidate{clean, reason})
		}
	}
	if g.SavePath != "" {
		add(g.SavePath, "之前填写的存档目录，确认后启用备份")
	}
	if g.FolderPath != "" {
		for _, name := range []string{"savedata", "save", "saves", "SaveData", "data/save", "game/saves", "www/save"} {
			add(filepath.Join(g.FolderPath, filepath.FromSlash(name)), "游戏目录内的常见存档位置")
		}
	}
	names := []string{searchName(g.Title), searchName(g.OriginalTitle), searchName(g.Developer), searchName(filepath.Base(g.FolderPath))}
	roots := append([]string{}, windowsSaveRoots()...)
	if appdata := os.Getenv("APPDATA"); appdata != "" {
		roots = append(roots, filepath.Join(appdata, "RenPy"))
	}
	for _, root := range roots {
		if root == "" {
			continue
		}
		entries, _ := os.ReadDir(root)
		for _, entry := range entries {
			if !entry.IsDir() {
				continue
			}
			name := searchName(entry.Name())
			matched := false
			for _, want := range names {
				if len([]rune(want)) >= 3 && (strings.Contains(name, want) || strings.Contains(want, name)) && len([]rune(name)) >= 3 {
					matched = true
					break
				}
			}
			if !matched {
				continue
			}
			base := filepath.Join(root, entry.Name())
			add(base, "名称与作品或会社相符，请先确认内容")
			children, _ := os.ReadDir(base)
			for _, child := range children {
				if child.IsDir() && strings.Contains(searchName(child.Name()), "save") {
					add(filepath.Join(base, child.Name()), "匹配目录下的存档子目录")
				}
			}
		}
	}
	return result, nil
}

func (s *SaveService) Backups(gameID uint) ([]data.SaveBackup, error) {
	result := []data.SaveBackup{}
	err := s.store.DB.Where("game_id = ?", gameID).Order("created_at DESC, id DESC").Find(&result).Error
	return result, err
}

func (s *SaveService) Backup(gameID uint, label string) (BackupResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.play != nil {
		if err := s.play.ensureStopped(gameID); err != nil {
			return BackupResult{}, err
		}
	}
	return s.backup(gameID, label, false)
}

// Caller holds mu; automatic backups keep only the newest 10 unpinned archives.
func (s *SaveService) backup(gameID uint, label string, automatic bool) (BackupResult, error) {
	var result BackupResult
	var g data.Game
	if err := s.store.DB.First(&g, gameID).Error; err != nil {
		return result, err
	}
	locations, err := s.Locations(gameID)
	if err != nil {
		return result, err
	}
	if len(locations) == 0 {
		return result, fmt.Errorf("还没有确认存档位置")
	}
	for _, location := range locations {
		if _, err = s.validateLocation(g, location.Path, false); err != nil {
			return result, err
		}
	}
	return s.backupLocations(gameID, label, automatic, locations)
}

func (s *SaveService) backupLocations(gameID uint, label string, automatic bool, locations []data.SaveLocation) (BackupResult, error) {
	var result BackupResult
	dir := filepath.Join(s.root, strconv.FormatUint(uint64(gameID), 10))
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return result, err
	}
	archive := filepath.Join(dir, fmt.Sprintf("%d.zip", time.Now().UnixNano()))
	manifest, fingerprint, size, err := data.WriteSaveArchive(archive, locations)
	if err != nil {
		return result, err
	}
	keep := false
	defer func() {
		if !keep {
			_ = os.Remove(archive)
		}
	}()
	var previous data.SaveBackup
	if automatic && s.store.DB.Where("game_id = ?", gameID).Order("id DESC").First(&previous).Error == nil && previous.Fingerprint == fingerprint {
		if _, statErr := os.Stat(previous.Archive); statErr == nil {
			result.Unchanged = true
			result.Backup = &previous
			return result, nil
		}
	}
	encoded, err := json.Marshal(manifest)
	if err != nil {
		return result, err
	}
	b := data.SaveBackup{GameID: gameID, Label: strings.TrimSpace(label), Automatic: automatic, Pinned: !automatic, Size: size, FileCount: len(manifest.Files), Fingerprint: fingerprint, Archive: archive, Manifest: string(encoded)}
	if err = s.store.DB.Create(&b).Error; err != nil {
		return result, err
	}
	keep = true
	if automatic {
		var old []data.SaveBackup
		if s.store.DB.Where("game_id = ? AND automatic = ? AND pinned = ?", gameID, true, false).Order("id DESC").Offset(10).Find(&old).Error == nil {
			for _, item := range old {
				if s.archiveSafe(item) && os.Remove(item.Archive) == nil {
					s.store.DB.Delete(&item)
				}
			}
		}
	}
	result.Backup = &b
	s.changed(gameID)
	return result, nil
}

func (s *SaveService) archiveSafe(b data.SaveBackup) bool {
	return pathWithin(b.Archive, filepath.Join(s.root, strconv.FormatUint(uint64(b.GameID), 10))) && filepath.Ext(b.Archive) == ".zip"
}

func (s *SaveService) Pin(gameID, id uint, pinned bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	err := s.store.DB.Model(&data.SaveBackup{}).Where("game_id = ? AND id = ?", gameID, id).Update("pinned", pinned).Error
	if err == nil {
		s.changed(gameID)
	}
	return err
}

func (s *SaveService) DeleteBackup(gameID, id uint) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	var b data.SaveBackup
	if err := s.store.DB.Where("game_id = ?", gameID).First(&b, id).Error; err != nil {
		return err
	}
	if !s.archiveSafe(b) {
		return fmt.Errorf("备份路径无效")
	}
	if err := os.Remove(b.Archive); err != nil && !os.IsNotExist(err) {
		return err
	}
	err := s.store.DB.Delete(&b).Error
	if err == nil {
		s.changed(gameID)
	}
	return err
}

// Restore overlays only files present in the archive; extra current files are retained.
func (s *SaveService) Restore(gameID, id uint) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.play != nil {
		if err := s.play.ensureStopped(gameID); err != nil {
			return err
		}
	}
	var b data.SaveBackup
	if err := s.store.DB.Where("game_id = ?", gameID).First(&b, id).Error; err != nil {
		return err
	}
	if !s.archiveSafe(b) {
		return fmt.Errorf("备份路径无效")
	}
	var manifest data.SaveManifest
	if err := json.Unmarshal([]byte(b.Manifest), &manifest); err != nil {
		return err
	}
	locations, err := s.Locations(gameID)
	if err != nil {
		return err
	}
	current := map[uint]string{}
	confirmed := map[string]string{}
	for _, location := range locations {
		confirmed[strings.ToLower(location.Path)] = location.Path
	}
	var g data.Game
	if err = s.store.DB.First(&g, gameID).Error; err != nil {
		return err
	}
	for _, location := range manifest.Locations {
		path, ok := confirmed[strings.ToLower(location.Path)]
		if !ok {
			return fmt.Errorf("存档位置已移除或更改，无法恢复这份备份；请先重新确认原位置")
		}
		current[location.ID] = path
		if _, err = s.validateLocation(g, location.Path, true); err != nil {
			return err
		}
	}
	stage, err := os.MkdirTemp(s.root, "restore-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	if err = data.StageSaveArchive(b.Archive, stage, manifest); err != nil {
		return fmt.Errorf("备份校验失败，当前存档未修改：%w", err)
	}
	// Protect all remaining current files, including when one other save directory
	// has been deleted and is precisely what the player is trying to recover.
	currentLocations := []data.SaveLocation{}
	for _, location := range locations {
		hasFiles := false
		walkErr := filepath.WalkDir(location.Path, func(path string, e os.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if !e.IsDir() {
				hasFiles = true
			}
			return nil
		})
		if walkErr != nil && !os.IsNotExist(walkErr) {
			return walkErr
		}
		if hasFiles {
			if _, err = s.validateLocation(g, location.Path, false); err != nil {
				return err
			}
			currentLocations = append(currentLocations, location)
		}
	}
	if len(currentLocations) > 0 {
		if _, err = s.backupLocations(gameID, "恢复前自动保护", false, currentLocations); err != nil {
			return fmt.Errorf("无法备份当前存档，已取消恢复：%w", err)
		}
	}
	// Check every destination before the first write, including all existing parents.
	for _, entry := range manifest.Files {
		root, exists := current[entry.LocationID]
		if !exists {
			return fmt.Errorf("备份引用未知存档位置")
		}
		dst, e := data.SafeJoin(root, entry.RelPath)
		if e != nil {
			return e
		}
		for parent := dst; pathWithin(parent, root); parent = filepath.Dir(parent) {
			info, e := os.Lstat(parent)
			if os.IsNotExist(e) {
				continue
			}
			if e != nil {
				return e
			}
			if info.Mode()&os.ModeSymlink != 0 {
				return fmt.Errorf("恢复路径中存在链接：%s", parent)
			}
			resolved, e := filepath.EvalSymlinks(parent)
			if e != nil || !strings.EqualFold(resolved, parent) {
				return fmt.Errorf("恢复路径不安全：%s", parent)
			}
			if parent == root {
				break
			}
		}
	}
	for _, entry := range manifest.Files {
		src := filepath.Join(stage, fmt.Sprintf("%d", entry.LocationID), filepath.FromSlash(entry.RelPath))
		dst, _ := data.SafeJoin(current[entry.LocationID], entry.RelPath)
		if err = os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
			return fmt.Errorf("恢复中断，可使用恢复前备份重试：%w", err)
		}
		if err = replaceSaveFile(src, dst); err != nil {
			return fmt.Errorf("恢复中断，可使用恢复前备份重试：%w", err)
		}
	}
	s.changed(gameID)
	return nil
}

func replaceSaveFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.CreateTemp(filepath.Dir(dst), ".gw-save-")
	if err != nil {
		return err
	}
	tmp := out.Name()
	defer os.Remove(tmp)
	_, copyErr := io.Copy(out, in)
	syncErr := out.Sync()
	closeErr := out.Close()
	if copyErr != nil {
		return copyErr
	}
	if syncErr != nil {
		return syncErr
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(tmp, dst)
}

func (s *SaveService) changed(id uint) {
	if app := application.Get(); app != nil {
		app.Event.Emit("save:changed", int64(id))
	}
}
