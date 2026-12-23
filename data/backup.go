package data

import (
	"archive/zip"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

const MaxSaveBytes int64 = 1024 * 1024 * 1024
const MaxSaveFiles = 20000

type SaveManifest struct {
	Locations []SaveLocation `json:"locations"`
	Files     []SaveEntry    `json:"files"`
}

type SaveEntry struct {
	LocationID uint   `json:"locationId"`
	RelPath    string `json:"relPath"`
	Size       int64  `json:"size"`
	Digest     string `json:"digest"`
}

// PlainDirectory rejects links/junctions, including those in parent components.
// Missing final directories are allowed during recovery, but their parents must exist.
func PlainDirectory(path string, allowMissing bool) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	resolved, err := filepath.EvalSymlinks(abs)
	if os.IsNotExist(err) && allowMissing {
		parent, parentErr := filepath.EvalSymlinks(filepath.Dir(abs))
		if parentErr != nil {
			return "", parentErr
		}
		resolved, err = filepath.Join(parent, filepath.Base(abs)), nil
	}
	if err != nil {
		return "", err
	}
	if !strings.EqualFold(filepath.Clean(resolved), abs) {
		return "", fmt.Errorf("存档位置不能经过符号链接或目录联接：%s", path)
	}
	info, err := os.Stat(abs)
	if os.IsNotExist(err) && allowMissing {
		return abs, nil
	}
	if err != nil {
		return "", err
	}
	if !info.IsDir() {
		return "", fmt.Errorf("请选择存档文件夹：%s", path)
	}
	return abs, nil
}

// WriteSaveArchive reads every file and fingerprints actual content, so timestamp
// changes alone do not make another automatic backup. An incomplete archive is never published.
func WriteSaveArchive(dst string, locations []SaveLocation) (manifest SaveManifest, fingerprint string, size int64, err error) {
	manifest.Locations = append([]SaveLocation{}, locations...)
	sort.Slice(manifest.Locations, func(i, j int) bool { return manifest.Locations[i].ID < manifest.Locations[j].ID })
	f, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return manifest, "", 0, err
	}
	ok := false
	defer func() {
		_ = f.Close()
		if !ok {
			_ = os.Remove(dst)
		}
	}()
	zw := zip.NewWriter(f)
	defer func() { _ = zw.Close() }()
	var total int64
	for _, location := range manifest.Locations {
		root, rootErr := PlainDirectory(location.Path, false)
		if rootErr != nil {
			return manifest, "", 0, rootErr
		}
		err = filepath.WalkDir(root, func(path string, entry os.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if entry.Type()&os.ModeSymlink != 0 {
				return fmt.Errorf("存档中存在链接，请单独选择实际目录：%s", path)
			}
			if entry.IsDir() {
				_, e := PlainDirectory(path, false)
				return e
			}
			info, e := entry.Info()
			if e != nil {
				return e
			}
			if !info.Mode().IsRegular() {
				return fmt.Errorf("不支持的存档文件：%s", path)
			}
			if len(manifest.Files) >= MaxSaveFiles || total+info.Size() > MaxSaveBytes {
				return fmt.Errorf("存档超过 20000 个文件或 1 GiB，请缩小存档目录范围")
			}
			rel, e := filepath.Rel(root, path)
			if e != nil {
				return e
			}
			rel = filepath.ToSlash(rel)
			header, e := zip.FileInfoHeader(info)
			if e != nil {
				return e
			}
			header.Name = fmt.Sprintf("%d/%s", location.ID, rel)
			header.Method = zip.Deflate
			out, e := zw.CreateHeader(header)
			if e != nil {
				return e
			}
			in, e := os.Open(path)
			if e != nil {
				return e
			}
			hash := sha256.New()
			n, copyErr := io.Copy(io.MultiWriter(out, hash), io.LimitReader(in, MaxSaveBytes-total+1))
			after, statErr := in.Stat()
			_ = in.Close()
			if copyErr != nil {
				return copyErr
			}
			if statErr != nil {
				return statErr
			}
			if n != info.Size() || after.Size() != info.Size() || !after.ModTime().Equal(info.ModTime()) {
				return fmt.Errorf("存档正在写入，请退出游戏后重试：%s", path)
			}
			total += n
			manifest.Files = append(manifest.Files, SaveEntry{location.ID, rel, n, hex.EncodeToString(hash.Sum(nil))})
			return nil
		})
		if err != nil {
			return manifest, "", 0, err
		}
	}
	if len(manifest.Files) == 0 {
		return manifest, "", 0, fmt.Errorf("所选目录没有存档文件，请先在游戏内保存一次")
	}
	if err = zw.Close(); err != nil {
		return manifest, "", 0, err
	}
	if err = f.Sync(); err != nil {
		return manifest, "", 0, err
	}
	info, err := f.Stat()
	if err != nil {
		return manifest, "", 0, err
	}
	if err = f.Close(); err != nil {
		return manifest, "", 0, err
	}
	hash := sha256.New()
	for _, location := range manifest.Locations {
		fmt.Fprintf(hash, "%d:%s\x00", location.ID, location.Path)
	}
	for _, file := range manifest.Files {
		fmt.Fprintf(hash, "%d:%s:%d:%s\x00", file.LocationID, file.RelPath, file.Size, file.Digest)
	}
	ok = true
	return manifest, hex.EncodeToString(hash.Sum(nil)), info.Size(), nil
}

// StageSaveArchive validates the complete archive before touching any live saves.
func StageSaveArchive(archive, stage string, manifest SaveManifest) error {
	zr, err := zip.OpenReader(archive)
	if err != nil {
		return err
	}
	defer zr.Close()
	expected := make(map[string]SaveEntry)
	for _, file := range manifest.Files {
		clean, e := SafeRel(file.RelPath)
		if e != nil || clean != file.RelPath || strings.Contains(clean, ":") || strings.HasSuffix(clean, ".") || strings.HasSuffix(clean, " ") {
			return fmt.Errorf("备份文件路径无效")
		}
		key := fmt.Sprintf("%d/%s", file.LocationID, clean)
		if _, exists := expected[key]; exists {
			return fmt.Errorf("备份中存在重复文件")
		}
		expected[key] = file
	}
	if len(expected) == 0 || len(expected) > MaxSaveFiles || len(zr.File) != len(expected) {
		return fmt.Errorf("备份文件清单不完整")
	}
	var total int64
	for _, file := range zr.File {
		entry, exists := expected[file.Name]
		if !exists {
			return fmt.Errorf("备份中存在未登记文件：%s", file.Name)
		}
		delete(expected, file.Name)
		if entry.Size < 0 || entry.Size > MaxSaveBytes-total || file.UncompressedSize64 != uint64(entry.Size) {
			return fmt.Errorf("备份大小无效")
		}
		dst, e := SafeJoin(stage, file.Name)
		if e != nil {
			return e
		}
		if e = os.MkdirAll(filepath.Dir(dst), 0o700); e != nil {
			return e
		}
		out, e := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if e != nil {
			return e
		}
		in, e := file.Open()
		if e != nil {
			_ = out.Close()
			return e
		}
		hash := sha256.New()
		n, copyErr := io.Copy(io.MultiWriter(out, hash), io.LimitReader(in, entry.Size+1))
		_ = in.Close()
		closeErr := out.Close()
		if copyErr != nil {
			return copyErr
		}
		if closeErr != nil {
			return closeErr
		}
		if n != entry.Size || hex.EncodeToString(hash.Sum(nil)) != entry.Digest {
			return fmt.Errorf("备份校验失败：%s", file.Name)
		}
		total += n
	}
	return nil
}
