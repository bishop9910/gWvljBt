package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"gWvljBt/data"
	"github.com/wailsapp/wails/v3/pkg/application"
	"gorm.io/gorm"
)

type runningGame struct {
	session    data.PlaySession
	processes  map[uint32]uint64
	baseline   map[uint32]uint64
	folder     string
	rootPID    uint32
	rootExited chan struct{}
	fraction   time.Duration
}

type PlayService struct {
	store   *data.Store
	saves   *SaveService
	mu      sync.Mutex
	active  map[uint]*runningGame
	stop    chan struct{}
	wg      sync.WaitGroup
	closing bool
}

type ContinueGame struct {
	Game       data.Game         `json:"game"`
	Session    *data.PlaySession `json:"session"`
	LastBackup *data.SaveBackup  `json:"lastBackup"`
}

func NewPlayService(store *data.Store, saves *SaveService) *PlayService {
	return &PlayService{store: store, saves: saves, active: map[uint]*runningGame{}, stop: make(chan struct{})}
}

func (s *PlayService) recoverSessions() error {
	// Only credit durable heartbeats after a crash; never count the time the app was closed.
	return s.store.DB.Model(&data.PlaySession{}).Where("status = ?", "running").Updates(map[string]any{"status": "interrupted", "ended_at": gorm.Expr("last_seen_at"), "note": "上次管理器意外退出，请核对时长"}).Error
}

func (s *PlayService) isRunning(id uint) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, ok := s.active[id]
	return ok
}

func (s *PlayService) ensureStopped(id uint) error {
	if s.isRunning(id) {
		return fmt.Errorf("请先退出游戏，再备份、恢复或调整存档位置")
	}
	var g data.Game
	if err := s.store.DB.First(&g, id).Error; err != nil {
		return err
	}
	processes, err := processSnapshot()
	if err != nil {
		return fmt.Errorf("无法确认游戏是否已退出：%w", err)
	}
	for _, p := range processes {
		if p.Path != "" && (g.FolderPath != "" && pathWithin(p.Path, g.FolderPath) || g.ExePath != "" && strings.EqualFold(p.Path, g.ExePath)) {
			return fmt.Errorf("检测到游戏相关程序仍在运行，请先退出再操作存档")
		}
	}
	return nil
}

func (s *PlayService) launch(id uint) error {
	// Same order as save operations: no launch can race a restore or final backup.
	s.saves.mu.Lock()
	defer s.saves.mu.Unlock()
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closing {
		return fmt.Errorf("管理器正在退出")
	}
	if _, exists := s.active[id]; exists {
		return fmt.Errorf("这个游戏已经在运行并计时")
	}
	var g data.Game
	if err := s.store.DB.First(&g, id).Error; err != nil {
		return err
	}
	if g.FolderPath == "" {
		return fmt.Errorf("请先设置游戏安装目录")
	}
	folder, err := filepath.Abs(g.FolderPath)
	if err != nil {
		return err
	}
	if info, err := os.Stat(folder); err != nil || !info.IsDir() {
		return fmt.Errorf("游戏目录不存在：%s", folder)
	}
	exe := strings.TrimSpace(g.ExePath)
	if exe == "" {
		exe, err = findExecutable(folder)
		if err != nil {
			return err
		}
	}
	if !filepath.IsAbs(exe) {
		exe = filepath.Join(folder, exe)
	}
	before, err := processSnapshot()
	if err != nil {
		return fmt.Errorf("无法读取 Windows 进程列表：%w", err)
	}
	for _, p := range before {
		if p.Path != "" && pathWithin(p.Path, folder) {
			return fmt.Errorf("游戏目录下已有运行中的程序，请先退出后再通过管理器启动")
		}
	}
	now := time.Now()
	session := data.PlaySession{GameID: id, StartedAt: now, LastSeenAt: now, Status: "running"}
	if err = s.store.DB.Create(&session).Error; err != nil {
		return err
	}
	cmd := exec.Command(exe)
	cmd.Dir = filepath.Dir(exe)
	if err = cmd.Start(); err != nil {
		s.store.DB.Delete(&session)
		return fmt.Errorf("启动失败：%w", err)
	}
	r := &runningGame{session: session, processes: map[uint32]uint64{uint32(cmd.Process.Pid): 0}, baseline: map[uint32]uint64{}, folder: folder, rootPID: uint32(cmd.Process.Pid), rootExited: make(chan struct{})}
	for pid, p := range before {
		r.baseline[pid] = p.Created
	}
	s.active[id] = r
	go func() { _ = cmd.Wait(); close(r.rootExited) }()
	updates := map[string]any{"last_played_at": now}
	if g.PlayStatus == data.StatusUnplayed {
		updates["play_status"] = data.StatusPlaying
	}
	if err = s.store.DB.Model(&data.Game{}).Where("id = ?", id).Updates(updates).Error; err != nil {
		r.session.Note = "游戏已启动，但更新作品状态失败"
	}
	s.wg.Add(1)
	go s.monitor(id, r)
	s.changed(id)
	return nil
}

// monitor follows descendants plus newly created executables inside the game
// directory. A short grace period covers launchers that exit before the game appears.
func (s *PlayService) monitor(id uint, r *runningGame) {
	defer s.wg.Done()
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	last := time.Now()
	lastPersist := last
	emptySince := time.Time{}
	snapshotFailures := 0
	for {
		select {
		case <-s.stop:
			s.finish(id, r, "interrupted", "管理器已退出，计时在最后一次记录处停止", false)
			return
		case now := <-ticker.C:
			snapshot, err := processSnapshot()
			if err != nil {
				snapshotFailures++
				if snapshotFailures >= 30 {
					s.finish(id, r, "interrupted", "无法持续读取进程，请核对本次时长", false)
					return
				}
				last = now
				continue
			}
			snapshotFailures = 0
			alive := s.followProcesses(r, snapshot)
			if !alive {
				if emptySince.IsZero() {
					emptySince = now
				}
				if now.Sub(emptySince) >= 5*time.Second {
					s.finish(id, r, "completed", "", true)
					return
				}
			} else {
				emptySince = time.Time{}
			}
			delta := now.Sub(last)
			last = now
			s.mu.Lock()
			// A long scheduling gap (sleep/hibernation) is not charged as playing.
			if alive && delta > 0 && delta <= 5*time.Second {
				r.fraction += delta
				r.session.Seconds += int64(r.fraction / time.Second)
				r.fraction %= time.Second
			}
			r.session.LastSeenAt = now
			if now.Sub(lastPersist) >= 15*time.Second {
				if err = s.persist(r); err != nil {
					r.session.Note = "计时暂时无法保存，请检查数据目录空间"
				}
				lastPersist = now
			}
			s.mu.Unlock()
		}
	}
}

func (s *PlayService) followProcesses(r *runningGame, snapshot map[uint32]gameProcess) bool {
	if r.processes[r.rootPID] == 0 {
		select {
		case <-r.rootExited:
		default:
			if p, ok := snapshot[r.rootPID]; ok {
				r.processes[r.rootPID] = p.Created
			}
		}
	}
	// Expand repeatedly, because Toolhelp process order is unspecified.
	for pass := 0; pass < 8; pass++ {
		added := false
		for pid, p := range snapshot {
			if _, tracked := r.processes[pid]; tracked {
				continue
			}
			if old, existed := r.baseline[pid]; existed && (old == 0 || p.Created == 0 || old == p.Created) {
				continue
			}
			parentBirth, child := r.processes[p.Parent]
			parent, exists := snapshot[p.Parent]
			parentValid := child && parentBirth != 0 && (!exists || parent.Created == parentBirth) && p.Created >= parentBirth
			if parentValid || (p.Path != "" && pathWithin(p.Path, r.folder)) {
				r.processes[pid] = p.Created
				added = true
			}
		}
		if !added {
			break
		}
	}
	for pid, birth := range r.processes {
		if pid == r.rootPID {
			select {
			case <-r.rootExited:
				continue
			default:
				return true
			}
		}
		if p, ok := snapshot[pid]; ok && (birth == 0 || p.Created == 0 || birth == p.Created) {
			return true
		}
	}
	return false
}

// persist updates both the ledger and total in one transaction; credits are
// delta-based so correction/deletion never erases legacy manually entered hours.
func (s *PlayService) persist(r *runningGame) error {
	minutes := int(r.session.Seconds / 60)
	delta := minutes - r.session.CreditedMinutes
	err := s.store.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Model(&data.PlaySession{}).Where("id = ?", r.session.ID).Updates(map[string]any{"seconds": r.session.Seconds, "last_seen_at": r.session.LastSeenAt, "credited_minutes": minutes, "status": r.session.Status, "ended_at": r.session.EndedAt, "note": r.session.Note}).Error; err != nil {
			return err
		}
		return tx.Model(&data.Game{}).Where("id = ?", r.session.GameID).Update("playtime", gorm.Expr("MAX(0, playtime + ?)", delta)).Error
	})
	if err == nil {
		r.session.CreditedMinutes = minutes
	}
	return err
}

func (s *PlayService) finish(id uint, r *runningGame, status, note string, backup bool) {
	s.saves.mu.Lock()
	defer s.saves.mu.Unlock()
	s.mu.Lock()
	r.session.Status = status
	r.session.EndedAt = &r.session.LastSeenAt
	if note != "" {
		r.session.Note = note
	}
	if err := s.persist(r); err != nil {
		r.session.Note = "会话保存失败，请核对游玩时长"
	}
	delete(s.active, id)
	s.mu.Unlock()
	if backup {
		locations, err := s.saves.Locations(id)
		if err == nil && len(locations) > 0 {
			_, err = s.saves.backup(id, "退出游戏后自动备份", true)
		}
		if err != nil {
			s.store.DB.Model(&data.PlaySession{}).Where("id = ?", r.session.ID).Update("backup_error", err.Error())
		}
	}
	s.changed(id)
}

func (s *PlayService) Sessions(gameID uint) ([]data.PlaySession, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	result := []data.PlaySession{}
	err := s.store.DB.Where("game_id = ?", gameID).Order("id DESC").Limit(100).Find(&result).Error
	if r := s.active[gameID]; r != nil {
		for i := range result {
			if result[i].ID == r.session.ID {
				result[i] = r.session
			}
		}
	}
	return result, err
}

func (s *PlayService) UpdateSession(gameID, id uint, minutes int, note string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closing {
		return fmt.Errorf("管理器正在退出")
	}
	if minutes < 0 || minutes > 60*24*30 {
		return fmt.Errorf("时长应在 0 到 43200 分钟之间")
	}
	var item data.PlaySession
	if err := s.store.DB.Where("game_id = ?", gameID).First(&item, id).Error; err != nil {
		return err
	}
	if item.Status == "running" {
		return fmt.Errorf("请先退出游戏再修正会话")
	}
	delta := minutes - item.CreditedMinutes
	err := s.store.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Model(&item).Updates(map[string]any{"seconds": int64(minutes) * 60, "credited_minutes": minutes, "note": strings.TrimSpace(note), "status": "completed"}).Error; err != nil {
			return err
		}
		return tx.Model(&data.Game{}).Where("id = ?", gameID).Update("playtime", gorm.Expr("MAX(0, playtime + ?)", delta)).Error
	})
	if err == nil {
		s.changed(gameID)
	}
	return err
}

func (s *PlayService) DeleteSession(gameID, id uint) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	var item data.PlaySession
	if err := s.store.DB.Where("game_id = ?", gameID).First(&item, id).Error; err != nil {
		return err
	}
	if item.Status == "running" {
		return fmt.Errorf("运行中的会话不能删除")
	}
	err := s.store.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Model(&data.Game{}).Where("id = ?", gameID).Update("playtime", gorm.Expr("MAX(0, playtime - ?)", item.CreditedMinutes)).Error; err != nil {
			return err
		}
		return tx.Delete(&item).Error
	})
	if err == nil {
		s.changed(gameID)
	}
	return err
}

func (s *PlayService) SetResumeNote(gameID uint, note string) error {
	if len([]rune(note)) > 2000 {
		return fmt.Errorf("续玩提醒最多 2000 字")
	}
	err := s.store.DB.Model(&data.Game{}).Where("id = ?", gameID).Update("resume_note", strings.TrimSpace(note)).Error
	if err == nil {
		s.changed(gameID)
	}
	return err
}

func (s *PlayService) ContinueGames() ([]ContinueGame, error) {
	var games []data.Game
	err := s.store.DB.Where("play_status = ? OR id IN (?)", data.StatusPlaying, s.store.DB.Model(&data.PlaySession{}).Select("game_id").Where("status = ?", "running")).Order("last_played_at DESC, updated_at DESC").Limit(3).Find(&games).Error
	if err != nil {
		return nil, err
	}
	result := []ContinueGame{}
	for _, game := range games {
		item := ContinueGame{Game: game}
		sessions, err := s.Sessions(game.ID)
		if err != nil {
			return nil, err
		}
		if len(sessions) > 0 {
			session := sessions[0]
			item.Session = &session
		}
		var b data.SaveBackup
		if s.store.DB.Where("game_id = ?", game.ID).Order("id DESC").First(&b).Error == nil {
			item.LastBackup = &b
		}
		result = append(result, item)
	}
	return result, nil
}

func (s *PlayService) close() {
	s.mu.Lock()
	if s.closing {
		s.mu.Unlock()
		return
	}
	s.closing = true
	close(s.stop)
	s.mu.Unlock()
	s.wg.Wait()
}

func (s *PlayService) changed(id uint) {
	if app := application.Get(); app != nil {
		app.Event.Emit("play:changed", int64(id))
		app.Event.Emit("game:changed", int64(id))
	}
}
