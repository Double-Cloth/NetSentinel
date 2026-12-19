// Package volume 提供停机后的数据卷快照与恢复。
package volume

import (
	"archive/tar"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
)

func Backup(dataDir, archive string) (err error) {
	dataDir, archive, err = checkedPaths(dataDir, archive)
	if err != nil {
		return err
	}
	database, err := os.Stat(filepath.Join(dataDir, "netsentinel.db"))
	if err != nil {
		return fmt.Errorf("数据卷缺少 netsentinel.db: %w", err)
	}
	if !database.Mode().IsRegular() {
		return errors.New("netsentinel.db 必须是普通文件")
	}
	if err = absent(archive); err != nil {
		return err
	}
	if err = absent(archive + ".sha256"); err != nil {
		return err
	}
	output, err := os.CreateTemp(filepath.Dir(archive), ".netsentinel-backup-*")
	if err != nil {
		return err
	}
	defer os.Remove(output.Name())
	if err = output.Chmod(0600); err != nil {
		output.Close()
		return err
	}
	hash := sha256.New()
	gz := gzip.NewWriter(io.MultiWriter(output, hash))
	tw := tar.NewWriter(gz)
	err = filepath.WalkDir(dataDir, func(file string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if file == dataDir {
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() && !info.IsDir() {
			return fmt.Errorf("数据卷包含不支持的文件类型: %s", file)
		}
		rel, err := filepath.Rel(dataDir, file)
		if err != nil {
			return err
		}
		header, err := tar.FileInfoHeader(info, "")
		if err != nil {
			return err
		}
		header.Name = filepath.ToSlash(rel)
		if err := tw.WriteHeader(header); err != nil {
			return err
		}
		if info.IsDir() {
			return nil
		}
		input, err := os.Open(file)
		if err != nil {
			return err
		}
		_, copyErr := io.Copy(tw, input)
		closeErr := input.Close()
		if copyErr != nil {
			return copyErr
		}
		return closeErr
	})
	if closeErr := tw.Close(); err == nil {
		err = closeErr
	}
	if closeErr := gz.Close(); err == nil {
		err = closeErr
	}
	if syncErr := output.Sync(); err == nil {
		err = syncErr
	}
	if closeErr := output.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	// 并发备份可能同时通过前置检查。先独占同名侧车，待摘要落盘后再发布归档。
	sidecar := archive + ".sha256"
	checksum, err := os.OpenFile(sidecar, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			os.Remove(sidecar)
		}
	}()
	if _, err = checksum.WriteString(hex.EncodeToString(hash.Sum(nil)) + "\n"); err == nil {
		err = checksum.Sync()
	}
	if closeErr := checksum.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	if err = absent(archive); err != nil {
		return err
	}
	return os.Rename(output.Name(), archive)
}

func Restore(archive, dataDir string) error {
	var err error
	dataDir, archive, err = checkedPaths(dataDir, archive)
	if err != nil {
		return err
	}
	items, err := os.ReadDir(dataDir)
	if err != nil {
		return err
	}
	if len(items) != 0 {
		return errors.New("恢复目标数据卷必须为空")
	}
	want, err := os.ReadFile(archive + ".sha256")
	if err != nil {
		return err
	}
	if len(strings.TrimSpace(string(want))) != 64 {
		return errors.New("SHA-256 校验文件格式无效")
	}
	input, err := os.Open(archive)
	if err != nil {
		return err
	}
	defer input.Close()
	hash := sha256.New()
	if _, err = io.Copy(hash, input); err != nil {
		return err
	}
	if !strings.EqualFold(hex.EncodeToString(hash.Sum(nil)), strings.TrimSpace(string(want))) {
		return errors.New("备份文件 SHA-256 校验失败")
	}
	if _, err = input.Seek(0, io.SeekStart); err != nil {
		return err
	}
	// 先完整检查归档，防止部分解压后才发现非法路径或损坏。
	if err = walkArchive(input, nil); err != nil {
		return err
	}
	if _, err = input.Seek(0, io.SeekStart); err != nil {
		return err
	}
	return walkArchive(input, func(header *tar.Header, reader io.Reader) error {
		target := filepath.Join(dataDir, filepath.FromSlash(header.Name))
		if header.Typeflag == tar.TypeDir {
			return os.MkdirAll(target, fs.FileMode(header.Mode)&0777)
		}
		if err := os.MkdirAll(filepath.Dir(target), 0700); err != nil {
			return err
		}
		output, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_EXCL, fs.FileMode(header.Mode)&0777)
		if err != nil {
			return err
		}
		_, copyErr := io.CopyN(output, reader, header.Size)
		closeErr := output.Close()
		if copyErr != nil {
			return copyErr
		}
		return closeErr
	})
}

func checkedPaths(dataDir, archive string) (string, string, error) {
	dataDir, err := filepath.Abs(dataDir)
	if err != nil {
		return "", "", err
	}
	dataDir, err = filepath.EvalSymlinks(dataDir)
	if err != nil {
		return "", "", err
	}
	archive, err = filepath.Abs(archive)
	if err != nil {
		return "", "", err
	}
	parent, err := filepath.EvalSymlinks(filepath.Dir(archive))
	if err != nil {
		return "", "", err
	}
	archive = filepath.Join(parent, filepath.Base(archive))
	rel, err := filepath.Rel(dataDir, archive)
	if err != nil {
		return "", "", err
	}
	if rel == "." || rel != ".." && !strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
		return "", "", errors.New("备份文件必须位于数据卷之外")
	}
	return dataDir, archive, nil
}

func absent(file string) error {
	_, err := os.Lstat(file)
	if err == nil {
		return fmt.Errorf("目标已存在: %s", file)
	}
	if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

func walkArchive(input io.Reader, visit func(*tar.Header, io.Reader) error) error {
	gz, err := gzip.NewReader(input)
	if err != nil {
		return err
	}
	defer gz.Close()
	reader := tar.NewReader(gz)
	// seen 区分文件和目录，parents 同时记录子项隐含的目录，顺序不影响冲突检测。
	seen := make(map[string]bool)
	parents := make(map[string]bool)
	for {
		header, err := reader.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return err
		}
		name := strings.TrimSuffix(header.Name, "/")
		if name == "" || name == "." || path.IsAbs(name) || path.Clean(name) != name || name == ".." || strings.HasPrefix(name, "../") || strings.ContainsAny(name, "\\:") {
			return fmt.Errorf("归档包含非法路径: %q", header.Name)
		}
		if header.Typeflag != tar.TypeDir && header.Typeflag != tar.TypeReg && header.Typeflag != tar.TypeRegA {
			return fmt.Errorf("归档包含不支持的文件类型: %q", name)
		}
		if name == "netsentinel.db" && header.Typeflag != tar.TypeReg && header.Typeflag != tar.TypeRegA {
			return errors.New("归档中的 netsentinel.db 必须是普通文件")
		}
		if _, exists := seen[name]; exists {
			return fmt.Errorf("归档包含重复路径: %q", name)
		}
		isDir := header.Typeflag == tar.TypeDir
		if !isDir && parents[name] {
			return fmt.Errorf("归档中文件与目录冲突: %q", name)
		}
		for dir := path.Dir(name); dir != "."; dir = path.Dir(dir) {
			if directory, ok := seen[dir]; ok && !directory {
				return fmt.Errorf("归档中文件与目录冲突: %q", dir)
			}
			if parents[dir] {
				break
			}
			parents[dir] = true
		}
		seen[name] = isDir
		if visit != nil {
			if err := visit(header, reader); err != nil {
				return err
			}
		} else if _, err := io.Copy(io.Discard, reader); err != nil {
			return err
		}
	}
	// tar 的结束标记可能早于 gzip 的校验尾。读到压缩流末尾才能确认 CRC。
	if _, err := io.Copy(io.Discard, gz); err != nil {
		return err
	}
	if _, ok := seen["netsentinel.db"]; !ok {
		return errors.New("归档缺少 netsentinel.db")
	}
	return nil
}
