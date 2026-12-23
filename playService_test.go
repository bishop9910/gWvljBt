package main

import (
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"gWvljBt/data"
)

func TestMain(m *testing.M) {
	if os.Getenv("GWVLJBT_PLAY_TEST_HELPER") == "1" {
		if len(os.Args) > 1 && os.Args[1] == "child" {
			time.Sleep(500 * time.Millisecond)
			_ = os.WriteFile(os.Getenv("GWVLJBT_PLAY_TEST_SAVE"), []byte("saved after playing"), 0o600)
			time.Sleep(2500 * time.Millisecond)
			os.Exit(0)
		}
		exe, _ := os.Executable()
		child := exec.Command(exe, "child")
		if err := child.Start(); err != nil {
			os.Exit(2)
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func TestRealLauncherChildExitAndAutomaticBackup(t *testing.T) {
	_, saves, play, g := testServices(t)
	saveFile := filepath.Join(g.FolderPath, "savedata", "slot.dat")
	writeTestSave(t, saveFile, "before")
	if _, err := saves.AddLocation(g.ID, filepath.Dir(saveFile)); err != nil {
		t.Fatal(err)
	}
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	in, err := os.Open(self)
	if err != nil {
		t.Fatal(err)
	}
	defer in.Close()
	helper := filepath.Join(g.FolderPath, "game.exe")
	out, err := os.Create(helper)
	if err != nil {
		t.Fatal(err)
	}
	_, err = io.Copy(out, in)
	closeErr := out.Close()
	if err != nil {
		t.Fatal(err)
	}
	if closeErr != nil {
		t.Fatal(closeErr)
	}
	t.Setenv("GWVLJBT_PLAY_TEST_HELPER", "1")
	t.Setenv("GWVLJBT_PLAY_TEST_SAVE", saveFile)
	if err = play.launch(g.ID); err != nil {
		t.Fatal(err)
	}
	defer play.close()
	if err = play.launch(g.ID); err == nil {
		t.Fatal("duplicate launch accepted")
	}
	deadline := time.Now().Add(18 * time.Second)
	for time.Now().Before(deadline) {
		time.Sleep(100 * time.Millisecond)
		items, e := saves.Backups(g.ID)
		if e != nil {
			t.Fatal(e)
		}
		if len(items) > 0 {
			sessions, e := play.Sessions(g.ID)
			if e != nil {
				t.Fatal(e)
			}
			if sessions[0].Status != "completed" || sessions[0].Seconds < 1 {
				t.Fatalf("launcher child was not timed: %+v", sessions)
			}
			if !items[0].Automatic {
				t.Fatal("exit backup was not automatic")
			}
			contents, _ := os.ReadFile(saveFile)
			if string(contents) != "saved after playing" {
				t.Fatal("helper did not save progress")
			}
			return
		}
	}
	t.Fatal("game exit did not trigger automatic backup")
}

func testServices(t *testing.T) (*data.Store, *SaveService, *PlayService, data.Game) {
	t.Helper()
	root := t.TempDir()
	store, err := data.Open(filepath.Join(root, "app", "app.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	saves := NewSaveService(store, filepath.Join(root, "app", "backups"))
	play := NewPlayService(store, saves)
	saves.play = play
	g := data.Game{Title: "Test game", FolderPath: filepath.Join(root, "game"), PlayStatus: data.StatusPlaying, Playtime: 100}
	if err = os.MkdirAll(g.FolderPath, 0o700); err != nil {
		t.Fatal(err)
	}
	if err = store.DB.Create(&g).Error; err != nil {
		t.Fatal(err)
	}
	return store, saves, play, g
}

func writeTestSave(t *testing.T, path, contents string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(contents), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestSaveBackupRestoreAndSafetyCopy(t *testing.T) {
	store, saves, _, g := testServices(t)
	path := filepath.Join(g.FolderPath, "savedata")
	file := filepath.Join(path, "slot.dat")
	writeTestSave(t, file, "before")
	location, err := saves.AddLocation(g.ID, path)
	if err != nil {
		t.Fatal(err)
	}
	result, err := saves.Backup(g.ID, "chapter one")
	if err != nil {
		t.Fatal(err)
	}
	writeTestSave(t, file, "after")
	writeTestSave(t, filepath.Join(path, "extra.dat"), "keep extra")
	if err = saves.Restore(g.ID, result.Backup.ID); err != nil {
		t.Fatal(err)
	}
	contents, err := os.ReadFile(file)
	if err != nil || string(contents) != "before" {
		t.Fatalf("restore failed: %s %v", contents, err)
	}
	if _, err = os.Stat(filepath.Join(path, "extra.dat")); err != nil {
		t.Fatal("restore removed extra files")
	}
	backups, err := saves.Backups(g.ID)
	if err != nil || len(backups) != 2 || backups[0].Label != "恢复前自动保护" {
		t.Fatalf("missing safety backup: %+v %v", backups, err)
	}
	if err = saves.Restore(g.ID, backups[0].ID); err != nil {
		t.Fatal(err)
	}
	contents, _ = os.ReadFile(file)
	if string(contents) != "after" {
		t.Fatal("safety backup did not preserve newer progress")
	}
	if err = saves.RemoveLocation(g.ID, location.ID); err != nil {
		t.Fatal(err)
	}
	if err = saves.Restore(g.ID, result.Backup.ID); err == nil {
		t.Fatal("restored unconfirmed location")
	}
	var count int64
	store.DB.Model(&data.SaveBackup{}).Where("game_id = ?", g.ID).Count(&count)
	if count != 3 {
		t.Fatalf("unexpected backups: %d", count)
	}
}

func TestAutomaticBackupDedupAndRetention(t *testing.T) {
	_, saves, _, g := testServices(t)
	path := filepath.Join(g.FolderPath, "save")
	file := filepath.Join(path, "slot.dat")
	writeTestSave(t, file, "0")
	if _, err := saves.AddLocation(g.ID, path); err != nil {
		t.Fatal(err)
	}
	manual, err := saves.Backup(g.ID, "keep this")
	if err != nil {
		t.Fatal(err)
	}
	same, err := saves.backup(g.ID, "auto", true)
	if err != nil || !same.Unchanged {
		t.Fatalf("did not skip unchanged save: %v", err)
	}
	for i := 0; i < 12; i++ {
		writeTestSave(t, file, time.Unix(int64(i), 0).String())
		if _, err = saves.backup(g.ID, "auto", true); err != nil {
			t.Fatal(err)
		}
	}
	items, err := saves.Backups(g.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 11 {
		t.Fatalf("expected 10 automatic + manual, got %d", len(items))
	}
	found := false
	for _, item := range items {
		if item.ID == manual.Backup.ID {
			found = true
		}
		if _, err = os.Stat(itemArchive(t, saves, item.ID)); err != nil {
			t.Fatal(err)
		}
	}
	if !found {
		t.Fatal("manual backup was pruned")
	}
}

func itemArchive(t *testing.T, saves *SaveService, id uint) string {
	t.Helper()
	var b data.SaveBackup
	if err := saves.store.DB.First(&b, id).Error; err != nil {
		t.Fatal(err)
	}
	return b.Archive
}

func TestSaveLocationGuardsAndCorruptRestore(t *testing.T) {
	_, saves, play, g := testServices(t)
	path := filepath.Join(g.FolderPath, "save")
	file := filepath.Join(path, "slot.dat")
	writeTestSave(t, file, "safe")
	if _, err := saves.AddLocation(g.ID, g.FolderPath); err == nil {
		t.Fatal("accepted entire game folder")
	}
	if _, err := saves.AddLocation(g.ID, filepath.Dir(g.FolderPath)); err == nil {
		t.Fatal("accepted game parent")
	}
	location, err := saves.AddLocation(g.ID, path)
	if err != nil {
		t.Fatal(err)
	}
	child := filepath.Join(path, "child")
	if err = os.Mkdir(child, 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err = saves.AddLocation(g.ID, child); err == nil {
		t.Fatal("accepted overlapping roots")
	}
	result, err := saves.Backup(g.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(itemArchive(t, saves, result.Backup.ID), []byte("corrupt"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err = saves.Restore(g.ID, result.Backup.ID); err == nil {
		t.Fatal("accepted corrupt backup")
	}
	contents, _ := os.ReadFile(file)
	if string(contents) != "safe" {
		t.Fatal("corruption damaged current save")
	}
	play.active[g.ID] = &runningGame{}
	if _, err = saves.Backup(g.ID, ""); err == nil {
		t.Fatal("backup allowed during play")
	}
	if err = saves.RemoveLocation(g.ID, location.ID); err == nil {
		t.Fatal("location removal allowed during play")
	}
	if err = saves.Restore(g.ID, result.Backup.ID); err == nil {
		t.Fatal("restore allowed during play")
	}
}

func TestRestoreMissingDirectoryAndReconfirmedLocation(t *testing.T) {
	_, saves, _, g := testServices(t)
	first := filepath.Join(g.FolderPath, "save")
	second := filepath.Join(filepath.Dir(g.FolderPath), "external", "progress")
	writeTestSave(t, filepath.Join(first, "slot.dat"), "first old")
	writeTestSave(t, filepath.Join(second, "global.dat"), "second old")
	location, err := saves.AddLocation(g.ID, first)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = saves.AddLocation(g.ID, second); err != nil {
		t.Fatal(err)
	}
	b, err := saves.Backup(g.ID, "both locations")
	if err != nil {
		t.Fatal(err)
	}
	if err = saves.RemoveLocation(g.ID, location.ID); err != nil {
		t.Fatal(err)
	}
	if _, err = saves.AddLocation(g.ID, first); err != nil {
		t.Fatal(err)
	}
	if err = os.Remove(filepath.Join(first, "slot.dat")); err != nil {
		t.Fatal(err)
	}
	if err = os.Remove(first); err != nil {
		t.Fatal(err)
	}
	writeTestSave(t, filepath.Join(second, "global.dat"), "second new")
	if err = saves.Restore(g.ID, b.Backup.ID); err != nil {
		t.Fatal(err)
	}
	contents, _ := os.ReadFile(filepath.Join(first, "slot.dat"))
	if string(contents) != "first old" {
		t.Fatal("missing save directory not restored")
	}
	items, err := saves.Backups(g.ID)
	if err != nil || len(items) != 2 {
		t.Fatalf("missing safety copy: %v %+v", err, items)
	}
	if err = saves.Restore(g.ID, items[0].ID); err != nil {
		t.Fatal(err)
	}
	contents, _ = os.ReadFile(filepath.Join(second, "global.dat"))
	if string(contents) != "second new" {
		t.Fatal("remaining current progress not protected")
	}
}

func TestGameEditorPreservesLiveTimeAndResumeNote(t *testing.T) {
	store, saves, play, g := testServices(t)
	games := NewGameService(store, nil)
	games.play = play
	play.active[g.ID] = &runningGame{}
	if err := play.SetResumeNote(g.ID, "chapter four"); err != nil {
		t.Fatal(err)
	}
	input := GameInput{Title: g.Title, FolderPath: g.FolderPath, PlayStatus: g.PlayStatus, Playtime: 1}
	updated, err := games.Update(g.ID, input)
	if err != nil {
		t.Fatal(err)
	}
	if updated.Playtime != 100 || updated.ResumeNote != "chapter four" {
		t.Fatalf("editor overwrote session fields: %+v", updated)
	}
	if err = games.Delete(g.ID); err == nil {
		t.Fatal("deleted a running game")
	}
	delete(play.active, g.ID)
	if _, err = saves.AddLocation(g.ID, g.FolderPath); err == nil {
		t.Fatal("accepted game root")
	}
}

func TestSessionCreditsCorrectionDeletionAndRecovery(t *testing.T) {
	store, _, play, g := testServices(t)
	now := time.Now()
	session := data.PlaySession{GameID: g.ID, StartedAt: now, LastSeenAt: now, Status: "running"}
	if err := store.DB.Create(&session).Error; err != nil {
		t.Fatal(err)
	}
	r := &runningGame{session: session}
	r.session.Seconds = 125
	if err := play.persist(r); err != nil {
		t.Fatal(err)
	}
	if err := play.persist(r); err != nil {
		t.Fatal(err)
	}
	store.DB.First(&g, g.ID)
	if g.Playtime != 102 {
		t.Fatalf("double credited or missing time: %d", g.Playtime)
	}
	if err := play.recoverSessions(); err != nil {
		t.Fatal(err)
	}
	var recovered data.PlaySession
	store.DB.First(&recovered, session.ID)
	if recovered.Status != "interrupted" || recovered.Seconds != 125 || recovered.EndedAt == nil {
		t.Fatalf("bad crash recovery: %+v", recovered)
	}
	if err := play.UpdateSession(g.ID, session.ID, 3, "corrected"); err != nil {
		t.Fatal(err)
	}
	store.DB.First(&g, g.ID)
	if g.Playtime != 103 {
		t.Fatalf("wrong correction: %d", g.Playtime)
	}
	if err := play.DeleteSession(g.ID, session.ID); err != nil {
		t.Fatal(err)
	}
	store.DB.First(&g, g.ID)
	if g.Playtime != 100 {
		t.Fatalf("legacy manual time changed: %d", g.Playtime)
	}
}

func TestWindowsProcessTrackingLauncherAndPIDReuse(t *testing.T) {
	play := &PlayService{}
	root := uint32(10)
	done := make(chan struct{})
	close(done)
	r := &runningGame{rootPID: root, rootExited: done, folder: `D:\games\story`, processes: map[uint32]uint64{root: 100}, baseline: map[uint32]uint64{99: 50}}
	// A launcher has already exited; its child must keep the session running.
	if !play.followProcesses(r, map[uint32]gameProcess{20: {PID: 20, Parent: root, Created: 110, Path: `D:\games\story\game.exe`}}) {
		t.Fatal("lost launcher child")
	}
	if play.followProcesses(r, map[uint32]gameProcess{20: {PID: 20, Created: 999, Path: `C:\unrelated.exe`}, root: {PID: root, Created: 900, Path: `C:\unrelated.exe`}}) {
		t.Fatal("recycled PID kept game alive")
	}
	if play.followProcesses(r, map[uint32]gameProcess{99: {PID: 99, Created: 50, Path: `D:\games\story\old.exe`}}) {
		t.Fatal("attached a pre-existing process")
	}
	if !play.followProcesses(r, map[uint32]gameProcess{30: {PID: 30, Parent: 1, Created: 120, Path: `D:\games\story\game.exe`}}) {
		t.Fatal("lost detached game executable")
	}
	if play.followProcesses(r, map[uint32]gameProcess{}) {
		t.Fatal("session stayed alive without processes")
	}
}
