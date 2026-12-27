package updater

import (
	"archive/tar"
	"archive/zip"
	"bufio"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path"
	"strings"
)

type FilePerm os.FileMode

const (
	BinPerm FilePerm = 0o755
)

// ParseSHA256Sums extracts the expected lowercase SHA-256 hex digest for targetAsset from SHA256SUMS.txt.
func ParseSHA256Sums(raw []byte, targetAsset string) (string, bool) {
	var (
		want    = strings.TrimSpace(targetAsset)
		scanner = bufio.NewScanner(bytes.NewReader(raw))
	)
	if want == "" {
		return "", false
	}
	for scanner.Scan() {
		var (
			fields = strings.Fields(strings.TrimSpace(scanner.Text()))
		)
		if len(fields) < 2 {
			continue
		}
		var (
			digest = strings.ToLower(fields[0])
			name   = strings.TrimPrefix(fields[1], string(StarMark))
		)
		if len(digest) != int(ShaHexLen) || !isHexString(digest) {
			continue
		}
		if name == want || path.Base(strings.ReplaceAll(name, string(PathBackslash), string(PathSlash))) == want {
			return digest, true
		}
	}
	return "", false
}

func isHexString(s string) bool {
	if _, err := hex.DecodeString(s); err != nil {
		return false
	}
	return true
}

// HashFile computes the lowercase SHA-256 hex digest of a local file.
func HashFile(filePath string) (string, error) {
	f, err := os.Open(filePath)
	if err != nil {
		return "", err
	}
	defer f.Close()

	var (
		h = sha256.New()
	)
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func isUnsafePath(rawName string) bool {
	if rawName == "" || strings.Contains(rawName, string(PathNull)) {
		return true
	}
	if strings.HasPrefix(rawName, string(PathSlash)) || strings.HasPrefix(rawName, string(PathBackslash)) {
		return true
	}
	var (
		norm = strings.ReplaceAll(rawName, string(PathBackslash), string(PathSlash))
	)
	if strings.Contains(norm, string(PathColon)) {
		return true
	}
	for _, seg := range strings.Split(norm, string(PathSlash)) {
		if seg == string(PathParent) {
			return true
		}
	}
	return false
}

// ExtractBinary validates every archive entry against zip-slip and symlinks,
// then extracts only the expected platform binary into dstPath.
func ExtractBinary(archivePath string, isZip bool, expectedBin string, dstPath string) error {
	if isZip {
		return extractFromZip(archivePath, expectedBin, dstPath)
	}
	return extractFromTarGz(archivePath, expectedBin, dstPath)
}

func extractFromZip(archivePath string, expectedBin string, dstPath string) error {
	zr, err := zip.OpenReader(archivePath)
	if err != nil {
		return errors.New(string(ErrArchiveFail))
	}
	defer zr.Close()

	var (
		target *zip.File
	)
	for _, f := range zr.File {
		if isUnsafePath(f.Name) {
			return errors.New(string(ErrArchiveFail))
		}
		if f.Mode()&os.ModeSymlink != 0 {
			return errors.New(string(ErrArchiveFail))
		}
		if f.FileInfo().IsDir() {
			continue
		}
		var (
			norm = strings.ReplaceAll(f.Name, string(PathBackslash), string(PathSlash))
		)
		if path.Base(norm) == expectedBin {
			target = f
		}
	}
	if target == nil {
		return errors.New(string(ErrArchiveFail))
	}
	rc, err := target.Open()
	if err != nil {
		return errors.New(string(ErrArchiveFail))
	}
	defer rc.Close()

	return writeLimitedBin(dstPath, rc)
}

func extractFromTarGz(archivePath string, expectedBin string, dstPath string) error {
	f, err := os.Open(archivePath)
	if err != nil {
		return errors.New(string(ErrArchiveFail))
	}
	defer f.Close()

	gr, err := gzip.NewReader(f)
	if err != nil {
		return errors.New(string(ErrArchiveFail))
	}
	defer gr.Close()

	var (
		tr    = tar.NewReader(gr)
		found bool
	)
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			_ = os.Remove(dstPath)
			return errors.New(string(ErrArchiveFail))
		}
		if isUnsafePath(hdr.Name) {
			_ = os.Remove(dstPath)
			return errors.New(string(ErrArchiveFail))
		}
		if hdr.Typeflag == tar.TypeSymlink || hdr.Typeflag == tar.TypeLink {
			_ = os.Remove(dstPath)
			return errors.New(string(ErrArchiveFail))
		}
		if hdr.Typeflag != tar.TypeReg {
			continue
		}
		var (
			norm = strings.ReplaceAll(hdr.Name, string(PathBackslash), string(PathSlash))
		)
		if path.Base(norm) == expectedBin {
			if err := writeLimitedBin(dstPath, tr); err != nil {
				_ = os.Remove(dstPath)
				return err
			}
			found = true
		}
	}
	if !found {
		return errors.New(string(ErrArchiveFail))
	}
	return nil
}

func writeLimitedBin(dstPath string, src io.Reader) error {
	out, err := os.OpenFile(dstPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, os.FileMode(BinPerm))
	if err != nil {
		return errors.New(string(ErrArchiveFail))
	}
	var (
		limited = io.LimitReader(src, int64(MaxArchiveBytes)+1)
	)
	n, copyErr := io.Copy(out, limited)
	closeErr := out.Close()
	if copyErr != nil || closeErr != nil || n == 0 || n > int64(MaxArchiveBytes) {
		_ = os.Remove(dstPath)
		return errors.New(string(ErrArchiveFail))
	}
	return nil
}
