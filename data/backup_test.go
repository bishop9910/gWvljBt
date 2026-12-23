package data

import (
	"archive/zip"
	"os"
	"path/filepath"
	"testing"
)

func putSave(t *testing.T, path, contents string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(contents), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestArchiveMultipleLocationsAndContentFingerprint(t *testing.T) {
	root := t.TempDir()
	first := filepath.Join(root, "game", "savedata")
	second := filepath.Join(root, "profile", "progress")
	putSave(t, filepath.Join(first, "slot1.dat"), "chapter one")
	putSave(t, filepath.Join(second, "sub", "global.dat"), "unlocks")
	locations := []SaveLocation{{ID: 2, Path: second}, {ID: 1, Path: first}}
	manifest, hash, size, err := WriteSaveArchive(filepath.Join(root, "first.zip"), locations)
	if err != nil {
		t.Fatal(err)
	}
	if len(manifest.Files) != 2 || size == 0 {
		t.Fatalf("unexpected archive: %+v", manifest)
	}
	_, same, _, err := WriteSaveArchive(filepath.Join(root, "same.zip"), locations)
	if err != nil || hash != same {
		t.Fatalf("unchanged contents: %s %s %v", hash, same, err)
	}
	putSave(t, filepath.Join(first, "slot1.dat"), "chapter two")
	_, different, _, err := WriteSaveArchive(filepath.Join(root, "different.zip"), locations)
	if err != nil || different == hash {
		t.Fatalf("content change not detected: %v", err)
	}
	stage := filepath.Join(root, "stage")
	if err = StageSaveArchive(filepath.Join(root, "first.zip"), stage, manifest); err != nil {
		t.Fatal(err)
	}
	contents, err := os.ReadFile(filepath.Join(stage, "1", "slot1.dat"))
	if err != nil || string(contents) != "chapter one" {
		t.Fatalf("wrong staged save: %s %v", contents, err)
	}
	if err = os.Remove(filepath.Join(first, "slot1.dat")); err != nil {
		t.Fatal(err)
	}
	_, deleted, _, err := WriteSaveArchive(filepath.Join(root, "deleted.zip"), locations)
	if err != nil || deleted == different {
		t.Fatalf("file deletion not detected: %v", err)
	}
}

func TestArchiveRejectsEmptyAndUnreadableRoots(t *testing.T) {
	root := t.TempDir()
	empty := filepath.Join(root, "empty")
	if err := os.Mkdir(empty, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{empty, filepath.Join(root, "missing")} {
		archive := filepath.Join(root, "invalid.zip")
		if _, _, _, err := WriteSaveArchive(archive, []SaveLocation{{ID: 1, Path: path}}); err == nil {
			t.Fatal("accepted empty/missing location")
		}
		if _, err := os.Stat(archive); !os.IsNotExist(err) {
			t.Fatalf("partial archive was left behind: %v", err)
		}
	}
}

func TestStageRejectsCorruptionTraversalAndExtraFiles(t *testing.T) {
	root := t.TempDir()
	save := filepath.Join(root, "save")
	putSave(t, filepath.Join(save, "slot.dat"), "original")
	archive := filepath.Join(root, "valid.zip")
	manifest, _, _, err := WriteSaveArchive(archive, []SaveLocation{{ID: 1, Path: save}})
	if err != nil {
		t.Fatal(err)
	}
	manifest.Files[0].Digest = "incorrect"
	if err = StageSaveArchive(archive, filepath.Join(root, "bad-digest"), manifest); err == nil {
		t.Fatal("accepted incorrect digest")
	}
	manifest.Files[0].RelPath = "../../outside.dat"
	if err = StageSaveArchive(archive, filepath.Join(root, "traversal"), manifest); err == nil {
		t.Fatal("accepted path traversal")
	}
	f, err := os.Create(filepath.Join(root, "extra.zip"))
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	w, err := zw.Create("../../outside.dat")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = w.Write([]byte("outside"))
	_ = zw.Close()
	_ = f.Close()
	manifest.Files[0].RelPath = "slot.dat"
	if err = StageSaveArchive(filepath.Join(root, "extra.zip"), filepath.Join(root, "extra"), manifest); err == nil {
		t.Fatal("accepted unknown file")
	}
	if _, err = os.Stat(filepath.Join(root, "outside.dat")); !os.IsNotExist(err) {
		t.Fatal("wrote outside staging")
	}
}

func TestPlainDirectoryRejectsJunction(t *testing.T) {
	root := t.TempDir()
	real := filepath.Join(root, "real")
	if err := os.Mkdir(real, 0o700); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, "link")
	if err := os.Symlink(real, link); err != nil {
		t.Skip("Windows symlink creation is unavailable")
	}
	if _, err := PlainDirectory(link, false); err == nil {
		t.Fatal("accepted linked directory")
	}
}
