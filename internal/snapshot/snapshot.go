// Package snapshot writes the code of a commit into an analysis folder,
// from the download cache when possible and from GitHub otherwise.
//
// Archives come from the network and are untrusted: extraction refuses path
// traversal, links, and the configuration files Claude Code or Codex would
// read (.git, .claude, .mcp.json, CLAUDE.md, .codex, .agents, AGENTS.md).
package snapshot

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"

	"obvizard/internal/sourcecache"
)

const (
	maxFiles      = 300_000
	maxTotalBytes = 4 << 30
	progressEvery = 5000
)

// Source downloads the gzip-compressed archive of a commit.
type Source interface {
	Tarball(ctx context.Context, repository, sha string) (io.ReadCloser, error)
}

// Writer writes commits into folders. Cache may be nil.
type Writer struct {
	Source Source
	Cache  *sourcecache.Cache
}

// Write unpacks repository at sha into directory, which must not exist yet.
func (w Writer) Write(ctx context.Context, repository, sha, directory string, label sourcecache.Label, progress func(string)) error {
	if w.Cache != nil {
		if done, err := w.fromCache(ctx, sha, directory, label, progress); done || err != nil {
			return err
		}
	}
	progress("Downloading the code from GitHub")
	body, err := w.Source.Tarball(ctx, repository, sha)
	if err != nil {
		return err
	}
	defer body.Close()
	if w.Cache == nil {
		return Unpack(ctx, body, directory, progress)
	}
	download, err := w.Cache.Begin(sha)
	if err != nil {
		return Unpack(ctx, body, directory, progress)
	}
	// The archive is saved while it is unpacked, and kept only once complete.
	if err := unpackWhole(ctx, io.TeeReader(body, download), directory, progress); err != nil {
		download.Abort()
		return err
	}
	if download.Commit(label) == nil {
		progress("Saved the download for the next checks")
	}
	return nil
}

// fromCache unpacks a cached archive. A damaged one is discarded so the
// caller downloads it again.
func (w Writer) fromCache(ctx context.Context, sha, directory string, label sourcecache.Label, progress func(string)) (bool, error) {
	file, ok := w.Cache.Open(sha)
	if !ok {
		return false, nil
	}
	progress("Using the code downloaded for an earlier check")
	err := Unpack(ctx, file, directory, progress)
	file.Close()
	if err == nil {
		w.Cache.Used(sha, label)
		return true, nil
	}
	if ctx.Err() != nil {
		return false, ctx.Err()
	}
	w.Cache.Discard(sha)
	return false, os.RemoveAll(directory)
}

// Unpack extracts a gzip-compressed tar into directory.
func Unpack(ctx context.Context, archive io.Reader, directory string, progress func(string)) error {
	reader, err := gzip.NewReader(archive)
	if err != nil {
		return errors.New("Could not open the compressed GitHub archive.")
	}
	defer reader.Close()
	return unpackTar(ctx, reader, directory, progress)
}

// unpackWhole is Unpack, then reads what follows the last file, so the gzip
// checksum is verified and a copy of the stream holds the complete archive.
func unpackWhole(ctx context.Context, archive io.Reader, directory string, progress func(string)) error {
	reader, err := gzip.NewReader(archive)
	if err != nil {
		return errors.New("Could not open the compressed GitHub archive.")
	}
	defer reader.Close()
	if err := unpackTar(ctx, reader, directory, progress); err != nil {
		return err
	}
	if _, err := io.Copy(io.Discard, reader); err != nil {
		return errors.New("Source archive is incomplete.")
	}
	if _, err := io.Copy(io.Discard, archive); err != nil {
		return errors.New("Source archive is incomplete.")
	}
	return nil
}

func unpackTar(ctx context.Context, archive io.Reader, destination string, progress func(string)) error {
	if err := os.Mkdir(destination, 0o700); err != nil {
		return err
	}
	root, err := os.OpenRoot(destination)
	if err != nil {
		return err
	}
	defer root.Close()

	reader := tar.NewReader(archive)
	var total int64
	extracted := 0
	for files := 0; ; files++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		header, err := reader.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return errors.New("Source archive is incomplete.")
		}
		total += header.Size
		if files >= maxFiles || total > maxTotalBytes {
			return errors.New("Source archive is too large.")
		}
		name, ok := SafePath(header.Name)
		if !ok {
			continue
		}
		switch header.Typeflag {
		case tar.TypeDir:
			if err := root.MkdirAll(name, 0o700); err != nil {
				return err
			}
		case tar.TypeReg:
			if err := extractFile(root, name, reader); err != nil {
				return err
			}
			extracted++
			if extracted%progressEvery == 0 {
				progress(fmt.Sprintf("%d files extracted", extracted))
			}
		}
	}
}

func extractFile(root *os.Root, name string, contents io.Reader) error {
	if err := root.MkdirAll(filepath.Dir(name), 0o700); err != nil {
		return err
	}
	file, err := root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o400)
	if err != nil {
		return fmt.Errorf("Could not extract archive file %q: %w", name, err)
	}
	_, copyErr := io.Copy(file, contents)
	return errors.Join(copyErr, file.Close())
}

// SafePath turns an archive entry "<prefix>/<path>" into a local path, or
// reports false for an entry that must not be extracted.
func SafePath(raw string) (string, bool) {
	raw = strings.TrimSuffix(raw, "/")
	if !strings.Contains(raw, "/") || strings.Contains(raw, "\\") || path.IsAbs(raw) {
		return "", false
	}
	prefix, name, _ := strings.Cut(raw, "/")
	if prefix == "" || prefix == "." || prefix == ".." || !filepath.IsLocal(name) || path.Clean(name) != name {
		return "", false
	}
	for component := range strings.SplitSeq(name, "/") {
		if Reserved(component) {
			return "", false
		}
	}
	return filepath.FromSlash(name), true
}

// Reserved reports whether a file or folder name, in any case, is Git's own
// folder or one that configures Claude Code or Codex: an assistant would read
// it as instructions or settings, so the code it reads never has one.
func Reserved(name string) bool {
	switch strings.ToLower(name) {
	case ".git", ".claude", ".mcp.json", "claude.md", "claude.local.md",
		".codex", ".agents", "agents.md", "agents.override.md":
		return true
	}
	return false
}
