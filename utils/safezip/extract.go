package safezip

import (
	"archive/zip"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// Limits bounds archive extraction against zip bombs and oversized files.
type Limits struct {
	MaxFiles     int
	MaxFileSize  int64
	MaxTotalSize int64
}

// WithinDir reports whether path resides inside baseDir after cleaning.
func WithinDir(path, baseDir string) bool {
	absBase, err := filepath.Abs(baseDir)
	if err != nil {
		return false
	}
	absPath, err := filepath.Abs(path)
	if err != nil {
		return false
	}
	rel, err := filepath.Rel(absBase, absPath)
	if err != nil {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(os.PathSeparator)) && !filepath.IsAbs(rel)
}

// Validate inspects ZIP headers for count, declared sizes, and symlinks before extraction.
func Validate(files []*zip.File, limits Limits) error {
	if limits.MaxFiles > 0 && len(files) > limits.MaxFiles {
		return fmt.Errorf("archive has more than %d files", limits.MaxFiles)
	}
	var total uint64
	for _, f := range files {
		if f.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("archive contains forbidden symlink %q", f.Name)
		}
		if f.FileInfo().IsDir() {
			continue
		}
		if limits.MaxFileSize > 0 && f.UncompressedSize64 > uint64(limits.MaxFileSize) {
			return fmt.Errorf("archive file %q exceeds %d byte limit", f.Name, limits.MaxFileSize)
		}
		total += f.UncompressedSize64
		if limits.MaxTotalSize > 0 && total > uint64(limits.MaxTotalSize) {
			return fmt.Errorf("archive exceeds %d byte extraction limit", limits.MaxTotalSize)
		}
	}
	return nil
}

// Extract safely unpacks ZIP entries into dstDir while blocking symlinks,
// path traversal, and streaming decompression beyond limits.
func Extract(files []*zip.File, dstDir string, limits Limits) error {
	if err := Validate(files, limits); err != nil {
		return err
	}
	if err := os.MkdirAll(dstDir, 0o755); err != nil {
		return fmt.Errorf("failed to create destination directory: %w", err)
	}
	absDst, err := filepath.Abs(dstDir)
	if err != nil {
		return fmt.Errorf("failed to resolve destination directory: %w", err)
	}

	var totalExtracted int64
	for _, f := range files {
		if f.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("archive contains forbidden symlink %q", f.Name)
		}
		targetPath := filepath.Join(absDst, filepath.Clean(f.Name))
		if !WithinDir(targetPath, absDst) {
			return fmt.Errorf("illegal file path in zip: %q", f.Name)
		}
		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(targetPath, 0o755); err != nil {
				return fmt.Errorf("failed to create directory: %w", err)
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(targetPath), 0o755); err != nil {
			return fmt.Errorf("failed to create parent directory: %w", err)
		}

		rc, err := f.Open()
		if err != nil {
			return fmt.Errorf("failed to open archive file %q: %w", f.Name, err)
		}
		outFile, err := os.OpenFile(targetPath, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o644)
		if err != nil {
			_ = rc.Close()
			return fmt.Errorf("failed to create file %q: %w", f.Name, err)
		}

		limit := limits.MaxFileSize
		if limits.MaxTotalSize > 0 {
			remaining := limits.MaxTotalSize - totalExtracted
			if remaining < 0 {
				remaining = 0
			}
			if limit <= 0 || remaining < limit {
				limit = remaining
			}
		}

		var reader io.Reader = rc
		if limit > 0 {
			reader = io.LimitReader(rc, limit+1)
		}
		written, copyErr := io.Copy(outFile, reader)
		_ = outFile.Close()
		_ = rc.Close()
		if copyErr != nil {
			return fmt.Errorf("failed to extract file %q: %w", f.Name, copyErr)
		}
		if limit > 0 && written > limit {
			return fmt.Errorf("extracted content exceeds archive size limit at %q", f.Name)
		}
		totalExtracted += written
	}
	return nil
}
