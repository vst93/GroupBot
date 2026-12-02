package backup

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"groupbot/internal/config"
	"groupbot/internal/privatefs"
	"groupbot/internal/storage"
)

const (
	formatVersion = 1
	maxArchive    = int64(4 << 30)
	maxFile       = int64(1 << 30)
	maxFiles      = 100000
)

type File struct {
	Path   string `json:"path"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
}
type Scope struct {
	ExternalWorkspacesIncluded bool `json:"external_workspaces_included"`
	ExternalWorkspaceCount     int  `json:"external_workspace_count"`
}
type Manifest struct {
	FormatVersion int    `json:"format_version"`
	Application   string `json:"application"`
	CreatedAt     string `json:"created_at"`
	Files         []File `json:"files"`
	Scope         Scope  `json:"scope"`
}
type Report struct {
	Path                   string `json:"path"`
	FileCount              int    `json:"file_count"`
	ExternalWorkspaceCount int    `json:"external_workspace_count"`
	CreatedAt              string `json:"created_at"`
}
type sourceFile struct {
	File
	source string
}

func Create(ctx context.Context, root, output string) (report Report, err error) {
	root, err = filepath.Abs(root)
	if err != nil {
		return report, err
	}
	root, err = filepath.EvalSymlinks(root)
	if err != nil {
		return report, err
	}
	output, err = filepath.Abs(output)
	if err != nil {
		return report, err
	}
	if inside(root, output) {
		return report, errors.New("backup output must be outside the data directory")
	}
	outputParent, err := filepath.EvalSymlinks(filepath.Dir(output))
	if err != nil {
		return report, err
	}
	output = filepath.Join(outputParent, filepath.Base(output))
	if inside(root, output) {
		return report, errors.New("backup output must be outside the data directory")
	}
	if _, statErr := os.Lstat(output); statErr == nil {
		return report, errors.New("backup output already exists")
	} else if !errors.Is(statErr, os.ErrNotExist) {
		return report, statErr
	}
	store, err := openStore(root)
	if err != nil {
		return report, err
	}
	defer store.Close()
	if err = store.PrepareBackup(ctx); err != nil {
		return report, err
	}
	workspaceCount, err := store.WorkspaceCount(ctx)
	if err != nil {
		return report, err
	}
	files, err := collect(root)
	if err != nil {
		return report, err
	}
	created := time.Now().UTC().Format(time.RFC3339Nano)
	manifest := Manifest{FormatVersion: formatVersion, Application: "groupbot", CreatedAt: created, Scope: Scope{ExternalWorkspacesIncluded: false, ExternalWorkspaceCount: workspaceCount}}
	for _, file := range files {
		manifest.Files = append(manifest.Files, file.File)
	}
	body, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return report, err
	}
	body = append(body, '\n')
	if err = privatefs.CheckRoot(filepath.Dir(output)); err != nil {
		return report, err
	}
	tmp, err := os.CreateTemp(filepath.Dir(output), ".groupbot-backup-*")
	if err != nil {
		return report, err
	}
	tmpName := tmp.Name()
	defer func() {
		tmp.Close()
		if err != nil {
			os.Remove(tmpName)
		}
	}()
	if err = tmp.Chmod(0o600); err != nil {
		return report, err
	}
	if err = privatefs.CheckToken(tmp); err != nil {
		return report, err
	}
	zip, err := gzip.NewWriterLevel(tmp, gzip.BestSpeed)
	if err != nil {
		return report, err
	}
	zip.Name = "groupbot-backup.tar"
	zip.ModTime = time.Time{}
	archive := tar.NewWriter(zip)
	closeArchive := func() error {
		if closeErr := archive.Close(); closeErr != nil {
			return closeErr
		}
		return zip.Close()
	}
	if err = writeBytes(archive, "manifest.json", body); err != nil {
		_ = closeArchive()
		return report, err
	}
	for _, file := range files {
		if err = writeSource(archive, file); err != nil {
			_ = closeArchive()
			return report, err
		}
	}
	if err = closeArchive(); err != nil {
		return report, err
	}
	if err = tmp.Sync(); err != nil {
		return report, err
	}
	if err = tmp.Close(); err != nil {
		return report, err
	}
	if err = os.Rename(tmpName, output); err != nil {
		return report, err
	}
	if err = syncDir(filepath.Dir(output)); err != nil {
		return report, err
	}
	return Report{Path: output, FileCount: len(files), ExternalWorkspaceCount: workspaceCount, CreatedAt: created}, nil
}

func Restore(ctx context.Context, input, target string) (report Report, err error) {
	input, err = filepath.Abs(input)
	if err != nil {
		return report, err
	}
	target, err = filepath.Abs(target)
	if err != nil {
		return report, err
	}
	if _, statErr := os.Lstat(target); statErr == nil {
		return report, errors.New("restore target already exists")
	} else if !errors.Is(statErr, os.ErrNotExist) {
		return report, statErr
	}
	info, err := os.Lstat(input)
	if err != nil {
		return report, err
	}
	if !info.Mode().IsRegular() || info.Size() > maxArchive {
		return report, errors.New("backup must be a regular file no larger than 4 GiB")
	}
	file, err := os.Open(input)
	if err != nil {
		return report, err
	}
	defer file.Close()
	zip, err := gzip.NewReader(file)
	if err != nil {
		return report, errors.New("invalid backup compression")
	}
	defer zip.Close()
	archive := tar.NewReader(zip)
	header, err := archive.Next()
	if err != nil || header.Name != "manifest.json" || header.Typeflag != tar.TypeReg || header.Size < 1 || header.Size > 1<<20 {
		return report, errors.New("backup manifest must be the first regular entry")
	}
	manifestBody, err := io.ReadAll(io.LimitReader(archive, header.Size+1))
	if err != nil || int64(len(manifestBody)) != header.Size {
		return report, errors.New("truncated backup manifest")
	}
	var manifest Manifest
	decoder := json.NewDecoder(strings.NewReader(string(manifestBody)))
	decoder.DisallowUnknownFields()
	if err = decoder.Decode(&manifest); err != nil {
		return report, errors.New("invalid backup manifest")
	}
	if err = decoder.Decode(new(any)); !errors.Is(err, io.EOF) {
		return report, errors.New("invalid backup manifest")
	}
	expected, err := validateManifest(manifest)
	if err != nil {
		return report, err
	}
	if err = os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
		return report, err
	}
	if err = privatefs.CheckRoot(filepath.Dir(target)); err != nil {
		return report, err
	}
	stage, err := os.MkdirTemp(filepath.Dir(target), ".groupbot-restore-*")
	if err != nil {
		return report, err
	}
	if err = os.Chmod(stage, 0o700); err != nil {
		os.RemoveAll(stage)
		return report, err
	}
	defer func() {
		if err != nil {
			os.RemoveAll(stage)
		}
	}()
	seen := map[string]bool{}
	for {
		header, nextErr := archive.Next()
		if errors.Is(nextErr, io.EOF) {
			break
		}
		if nextErr != nil {
			return report, errors.New("invalid backup archive")
		}
		spec, ok := expected[header.Name]
		if !ok || seen[header.Name] || header.Typeflag != tar.TypeReg || header.Size != spec.Size {
			return report, errors.New("backup entry does not match manifest")
		}
		seen[header.Name] = true
		destination := filepath.Join(stage, filepath.FromSlash(header.Name))
		if !inside(stage, destination) {
			return report, errors.New("backup entry escapes restore target")
		}
		if err = os.MkdirAll(filepath.Dir(destination), 0o700); err != nil {
			return report, err
		}
		out, openErr := os.OpenFile(destination, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if openErr != nil {
			return report, openErr
		}
		hash := sha256.New()
		written, copyErr := io.Copy(io.MultiWriter(out, hash), io.LimitReader(archive, header.Size))
		syncErr := out.Sync()
		closeErr := out.Close()
		if copyErr != nil || syncErr != nil || closeErr != nil || written != header.Size || hex.EncodeToString(hash.Sum(nil)) != spec.SHA256 {
			return report, errors.New("backup entry checksum mismatch")
		}
	}
	if len(seen) != len(expected) {
		return report, errors.New("backup is missing a manifest entry")
	}
	if err = config.ValidateRestore(stage); err != nil {
		return report, fmt.Errorf("restored configuration is invalid: %w", err)
	}
	store, openErr := openStore(stage)
	if openErr != nil {
		return report, fmt.Errorf("restored database is invalid: %w", openErr)
	}
	count, countErr := store.WorkspaceCount(ctx)
	if countErr == nil && count != manifest.Scope.ExternalWorkspaceCount {
		countErr = errors.New("restored workspace scope does not match manifest")
	}
	if countErr == nil {
		countErr = store.PrepareBackup(ctx)
	}
	closeErr := store.Close()
	if countErr != nil {
		return report, countErr
	}
	if closeErr != nil {
		return report, closeErr
	}
	if err = syncTree(stage); err != nil {
		return report, err
	}
	if err = os.Rename(stage, target); err != nil {
		return report, err
	}
	if err = syncDir(filepath.Dir(target)); err != nil {
		return report, err
	}
	return Report{Path: target, FileCount: len(expected), ExternalWorkspaceCount: manifest.Scope.ExternalWorkspaceCount, CreatedAt: manifest.CreatedAt}, nil
}

func collect(root string) ([]sourceFile, error) {
	paths := []string{"config.json", "owner.token", "data/groupbot.db"}
	runtimeRoot := filepath.Join(root, "runtimes")
	if runtimeInfo, err := os.Lstat(runtimeRoot); err == nil {
		if !runtimeInfo.IsDir() || runtimeInfo.Mode()&os.ModeSymlink != 0 {
			return nil, errors.New("runtime backup root must be a regular directory")
		}
		err = filepath.WalkDir(runtimeRoot, func(name string, entry fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if name == runtimeRoot {
				return nil
			}
			if entry.Type()&os.ModeSymlink != 0 {
				return errors.New("runtime backup does not allow symbolic links")
			}
			if entry.IsDir() {
				return nil
			}
			if !entry.Type().IsRegular() {
				return errors.New("runtime backup only allows regular files")
			}
			relative, relErr := filepath.Rel(root, name)
			if relErr != nil {
				return relErr
			}
			paths = append(paths, filepath.ToSlash(relative))
			return nil
		})
		if err != nil {
			return nil, err
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	sort.Strings(paths)
	files := make([]sourceFile, 0, len(paths))
	var total int64
	for _, relative := range paths {
		if !validPath(relative) {
			return nil, errors.New("backup source has an unsupported path")
		}
		source := filepath.Join(root, filepath.FromSlash(relative))
		info, err := os.Lstat(source)
		if err != nil {
			return nil, err
		}
		if !info.Mode().IsRegular() || info.Size() > maxFile {
			return nil, fmt.Errorf("backup source is not a supported regular file: %s", relative)
		}
		digest, err := hashFile(source)
		if err != nil {
			return nil, err
		}
		total += info.Size()
		if total > maxArchive || len(files) >= maxFiles {
			return nil, errors.New("backup source exceeds archive limits")
		}
		files = append(files, sourceFile{File: File{Path: relative, Size: info.Size(), SHA256: digest}, source: source})
	}
	return files, nil
}

func validateManifest(manifest Manifest) (map[string]File, error) {
	if manifest.FormatVersion != formatVersion || manifest.Application != "groupbot" || manifest.Scope.ExternalWorkspacesIncluded || manifest.Scope.ExternalWorkspaceCount < 0 || manifest.CreatedAt == "" || len(manifest.Files) < 3 || len(manifest.Files) > maxFiles {
		return nil, errors.New("unsupported backup manifest")
	}
	expected := map[string]File{}
	var total int64
	for _, file := range manifest.Files {
		if !validPath(file.Path) || file.Size < 0 || file.Size > maxFile || len(file.SHA256) != 64 {
			return nil, errors.New("invalid backup file manifest")
		}
		if _, err := hex.DecodeString(file.SHA256); err != nil {
			return nil, errors.New("invalid backup file checksum")
		}
		if _, duplicate := expected[file.Path]; duplicate {
			return nil, errors.New("duplicate backup manifest path")
		}
		expected[file.Path] = file
		total += file.Size
		if total > maxArchive {
			return nil, errors.New("backup manifest exceeds archive limits")
		}
	}
	for _, required := range []string{"config.json", "owner.token", "data/groupbot.db"} {
		if _, ok := expected[required]; !ok {
			return nil, errors.New("backup manifest is missing a required file")
		}
	}
	return expected, nil
}

func validPath(value string) bool {
	return value != "" && value == path.Clean(value) && !path.IsAbs(value) && value != "." && !strings.Contains(value, "\\") && filepath.IsLocal(filepath.FromSlash(value))
}
func inside(root, candidate string) bool {
	relative, err := filepath.Rel(root, candidate)
	return err == nil && (relative == "." || (relative != ".." && !strings.HasPrefix(relative, ".."+string(filepath.Separator))))
}
func hashFile(name string) (string, error) {
	file, _, err := openRegular(name)
	if err != nil {
		return "", err
	}
	defer file.Close()
	hash := sha256.New()
	if _, err = io.Copy(hash, io.LimitReader(file, maxFile+1)); err != nil {
		return "", err
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}
func openRegular(name string) (*os.File, os.FileInfo, error) {
	before, err := os.Lstat(name)
	if err != nil {
		return nil, nil, err
	}
	if !before.Mode().IsRegular() {
		return nil, nil, errors.New("backup source is not a regular file")
	}
	file, err := os.Open(name)
	if err != nil {
		return nil, nil, err
	}
	after, err := file.Stat()
	if err != nil || !after.Mode().IsRegular() || !os.SameFile(before, after) {
		file.Close()
		return nil, nil, errors.New("backup source changed before it was opened")
	}
	return file, after, nil
}
func writeBytes(archive *tar.Writer, name string, body []byte) error {
	if err := archive.WriteHeader(&tar.Header{Name: name, Mode: 0o600, Size: int64(len(body)), Typeflag: tar.TypeReg, ModTime: time.Unix(0, 0)}); err != nil {
		return err
	}
	_, err := archive.Write(body)
	return err
}
func writeSource(archive *tar.Writer, source sourceFile) error {
	if err := archive.WriteHeader(&tar.Header{Name: source.Path, Mode: 0o600, Size: source.Size, Typeflag: tar.TypeReg, ModTime: time.Unix(0, 0)}); err != nil {
		return err
	}
	file, info, err := openRegular(source.source)
	if err != nil {
		return err
	}
	defer file.Close()
	if info.Size() != source.Size {
		return errors.New("backup source changed while it was archived")
	}
	hash := sha256.New()
	written, err := io.Copy(io.MultiWriter(archive, hash), io.LimitReader(file, source.Size))
	if err != nil || written != source.Size || hex.EncodeToString(hash.Sum(nil)) != source.SHA256 {
		return errors.New("backup source changed while it was archived")
	}
	return nil
}
func syncTree(root string) error {
	return filepath.WalkDir(root, func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			return syncDir(name)
		}
		file, err := os.Open(name)
		if err != nil {
			return err
		}
		err = file.Sync()
		closeErr := file.Close()
		if err != nil {
			return err
		}
		return closeErr
	})
}
func syncDir(name string) error {
	directory, err := os.Open(name)
	if err != nil {
		return err
	}
	defer directory.Close()
	return directory.Sync()
}

// Preserve the explicit schema mode from the archive, without applying host
// environment overrides or converting a legacy database during backup/restore.
func openStore(root string) (*storage.Store, error) {
	cfg, err := config.LoadPersisted(root)
	if err != nil {
		return nil, err
	}
	if cfg.NativeDevelopment {
		return storage.OpenNativeDevelopment(filepath.Join(root, "data", "groupbot.db"))
	}
	return storage.Open(filepath.Join(root, "data", "groupbot.db"))
}
