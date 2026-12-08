package io

import (
	"archive/tar"
	"compress/gzip"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

func PackageDirGzip(srcDir, destTarGz string, force bool) error {
	if FileExists(destTarGz) && !force {
		return nil
	}

	if err := os.MkdirAll(filepath.Dir(destTarGz), 0o755); err != nil {
		return fmt.Errorf("create releases dir: %w", err)
	}

	out, err := CreateAtomic(destTarGz)
	if err != nil {
		return fmt.Errorf("create archive: %w", err)
	}

	gzw, err := gzip.NewWriterLevel(out, gzip.BestSpeed)
	if err != nil {
		out.Abort()
		return fmt.Errorf("create gzip writer: %w", err)
	}
	tw := tar.NewWriter(gzw)

	base := filepath.Base(srcDir)
	skipped := 0
	if err := filepath.Walk(srcDir, func(path string, info os.FileInfo, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel, err := filepath.Rel(srcDir, path)
		if err != nil {
			return err
		}
		if rel == "." {
			return nil
		}
		link := ""
		switch mode := info.Mode(); {
		case mode.IsDir(), mode.IsRegular():
		case mode&os.ModeSymlink != 0:
			if link, err = os.Readlink(path); err != nil {
				return err
			}
		default:
			skipped++
			return nil
		}
		hdr, err := tar.FileInfoHeader(info, link)
		if err != nil {
			return err
		}
		hdr.Name = filepath.ToSlash(filepath.Join(base, rel))
		if err := tw.WriteHeader(hdr); err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return nil
		}
		in, err := os.Open(path)
		if err != nil {
			return err
		}
		_, err = io.Copy(tw, in)
		_ = in.Close()
		return err
	}); err != nil {
		_ = tw.Close()
		_ = gzw.Close()
		out.Abort()
		return err
	}

	if err := tw.Close(); err != nil {
		_ = gzw.Close()
		out.Abort()
		return err
	}
	if err := gzw.Close(); err != nil {
		out.Abort()
		return err
	}
	if err := out.Commit(); err != nil {
		return err
	}
	if skipped > 0 {
		fmt.Fprintf(os.Stderr, "[boldkit] archive %s: skipped %d entries that are not regular files, directories or symlinks\n", destTarGz, skipped)
	}
	return nil
}
