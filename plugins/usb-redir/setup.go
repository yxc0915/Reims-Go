//go:build windows

// SPDX-License-Identifier: Apache-2.0

package main

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/Nwflower/reims-go/internal/atomicfile"
	"github.com/Nwflower/reims-go/pkg/pluginsdk"
)

const (
	kitURL    = "https://github.com/yxc0915/Reims-Go/releases/download/usb-redir-v0.1.0-alpha.1/Reims-Go-Native-USB-Plugin-0.1.0-alpha.1-win-x64.zip"
	kitSHA256 = "02fd056fd70ccc4cf3278aef52e20906d2c30838c8ccc82c80ee98518ab3981e"
	kitSize   = 133032441
	kitFile   = "usb-kit-02fd056f.zip"
)

type helperSetup struct {
	Phase   string `json:"phase,omitempty"`
	Percent int    `json:"percent,omitempty"`
	id      string
}

func (s helperSetup) busy() bool {
	return s.Phase == "downloading" || s.Phase == "installing"
}

// Called with p.mu held. Even a cached download can finish before the start
// RPC returns. The notification handler waits for us to record its ID.
func (p *plugin) startSetup(ctx context.Context, data string) {
	id, err := p.host.StartDownload(ctx, pluginsdk.DownloadRequest{
		URL: kitURL, SHA256: kitSHA256, Size: kitSize, Dest: filepath.Join(data, kitFile),
		Label: p.text("Windows USB helper", "Windows USB 助手"),
	})
	if err != nil || id == "" {
		p.setup = helperSetup{Phase: "failed"}
		return
	}
	p.setup = helperSetup{Phase: "downloading", id: id}
}

func (p *plugin) downloadProgress(_ context.Context, raw json.RawMessage) (any, error) {
	var event pluginsdk.DownloadEvent
	if err := json.Unmarshal(raw, &event); err != nil {
		return nil, err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.setup.Phase != "downloading" || event.ID != p.setup.id {
		return nil, nil
	}
	switch event.Status {
	case "running":
		p.setup.Percent = max(p.setup.Percent, min(100, int(event.Percent)))
	case "failed", "canceled":
		p.setup = helperSetup{Phase: event.Status}
	case "done":
		_, data, err := p.directories()
		if err != nil {
			p.setup = helperSetup{Phase: "failed"}
			return nil, err
		}
		p.setup = helperSetup{Phase: "installing"}
		go p.installHelper(data)
	}
	return nil, nil
}

func (p *plugin) installHelper(data string) {
	archive := filepath.Join(data, kitFile)
	// Never use a path from a progress notification. Verify the opened file
	// again before extracting executables from the shared download location.
	bundle, err := unpackHelper(data, archive, kitSHA256)
	_ = os.Remove(archive)
	p.mu.Lock()
	defer p.mu.Unlock()
	if err == nil {
		// Only publish a complete helper. The private folder is unique to
		// this attempt, so no files in a manually selected kit are replaced.
		err = atomicfile.WriteJSON(filepath.Join(data, "settings.json"), settings{Path: bundle.Root}, 0o600)
		if err != nil {
			_ = os.RemoveAll(filepath.Dir(bundle.Root))
		}
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "USB helper setup:", err)
		p.setup = helperSetup{Phase: "install_failed"}
		return
	}
	p.setup = helperSetup{}
	p.startScan(bundle)
}

func unpackHelper(data, archive, digest string) (helperBundle, error) {
	var empty helperBundle
	file, err := os.Open(archive)
	if err != nil {
		return empty, err
	}
	defer file.Close()
	hash := sha256.New()
	size, err := io.Copy(hash, io.LimitReader(file, kitSize+1))
	if err != nil || size > kitSize || fmt.Sprintf("%x", hash.Sum(nil)) != digest {
		return empty, errors.New("USB kit SHA-256 mismatch")
	}
	reader, err := zip.NewReader(file, size)
	if err != nil {
		return empty, err
	}
	dir, err := os.MkdirTemp(data, "kit-")
	if err != nil {
		return empty, err
	}
	ok := false
	defer func() {
		if !ok {
			_ = os.RemoveAll(dir)
		}
	}()
	root, err := os.OpenRoot(dir)
	if err != nil {
		return empty, err
	}
	defer root.Close()
	remaining := uint64(512 << 20)
	for _, entry := range reader.File {
		if !strings.HasPrefix(entry.Name, "Windows-USB/") || entry.FileInfo().IsDir() {
			continue
		}
		name, err := filepath.Localize(entry.Name)
		if err != nil || !entry.Mode().IsRegular() || entry.UncompressedSize64 > remaining {
			return empty, errors.New("invalid Windows-USB archive entry")
		}
		remaining -= entry.UncompressedSize64
		if err := extractEntry(root, name, entry); err != nil {
			return empty, err
		}
	}
	bundle, err := resolveBundle(filepath.Join(dir, "Windows-USB"))
	ok = err == nil
	return bundle, err
}

func extractEntry(root *os.Root, name string, entry *zip.File) error {
	if err := root.MkdirAll(filepath.Dir(name), 0o700); err != nil {
		return err
	}
	in, err := entry.Open()
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := root.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, copyErr := io.Copy(out, in)
	return errors.Join(copyErr, out.Close())
}
