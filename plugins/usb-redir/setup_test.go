//go:build windows

// SPDX-License-Identifier: Apache-2.0

package main

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Nwflower/reims-go/pkg/pluginsdk"
)

type setupHost struct {
	fakeHost
	data   string
	starts int
	req    pluginsdk.DownloadRequest
}

func (h *setupHost) InitInfo() pluginsdk.InitInfo {
	return pluginsdk.InitInfo{PluginID: pluginID, DataDir: h.data}
}

func (h *setupHost) CallHost(context.Context, string, any, any) error { return nil }

func (h *setupHost) StartDownload(_ context.Context, req pluginsdk.DownloadRequest) (string, error) {
	h.starts++
	h.req = req
	return fmt.Sprint(h.starts), nil
}

func testSetup(t *testing.T) (*plugin, *setupHost) {
	t.Helper()
	h := &setupHost{data: filepath.Join(t.TempDir(), "plugins", "data", pluginID)}
	if err := os.MkdirAll(h.data, 0o700); err != nil {
		t.Fatal(err)
	}
	return &plugin{host: h}, h
}

func runCommand(t *testing.T, p *plugin, name string) response {
	t.Helper()
	v, err := p.command(context.Background(), json.RawMessage(fmt.Sprintf(`{"command":%q}`, name)))
	if err != nil {
		t.Fatal(err)
	}
	return v.(response)
}

func progress(t *testing.T, p *plugin, id, phase string) {
	t.Helper()
	b, err := json.Marshal(pluginsdk.DownloadEvent{ID: id, Status: phase, Percent: 42})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.downloadProgress(context.Background(), b); err != nil {
		t.Fatal(err)
	}
}

func TestHelperSetupIsSingleFlightAndRetryable(t *testing.T) {
	p, h := testSetup(t)
	runCommand(t, p, "status")
	if h.starts != 0 {
		t.Fatal("status triggered a download")
	}
	runCommand(t, p, "scan")
	progress(t, p, "unrelated", "done")
	progress(t, p, "1", "running")
	got := runCommand(t, p, "scan")
	if h.starts != 1 || got.Setup.Percent != 42 || h.req.Dest != filepath.Join(h.data, kitFile) ||
		h.req.SHA256 != kitSHA256 || h.req.URL != kitURL || h.req.Size != kitSize {
		t.Fatalf("unexpected download: %+v, %+v", h, got)
	}
	if _, err := p.command(context.Background(), json.RawMessage(`{"command":"configure"}`)); err == nil {
		t.Fatal("configure accepted during download")
	}
	progress(t, p, "1", "canceled")
	if got := runCommand(t, p, "status"); got.Setup.Phase != "canceled" || h.starts != 1 {
		t.Fatal(got)
	}
	runCommand(t, p, "scan")
	progress(t, p, "1", "done")
	progress(t, p, "2", "failed")
	if got := runCommand(t, p, "status"); got.Setup.Phase != "failed" || h.starts != 2 {
		t.Fatal(got)
	}
}

func TestUnpackHelperRejectsInvalidKits(t *testing.T) {
	for _, name := range []string{"Windows-USB/../outside", "Windows-USB/bad:stream", "Windows-USB/deps/only", "unrelated.zip"} {
		dir := t.TempDir()
		archive := filepath.Join(dir, kitFile)
		var buf bytes.Buffer
		w := zip.NewWriter(&buf)
		if _, err := w.Create(name); err != nil {
			t.Fatal(err)
		}
		if err := w.Close(); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(archive, buf.Bytes(), 0o600); err != nil {
			t.Fatal(err)
		}
		for _, digest := range []string{kitSHA256, fmt.Sprintf("%x", sha256.Sum256(buf.Bytes()))} {
			if _, err := unpackHelper(dir, archive, digest); err == nil {
				t.Fatal("accepted invalid kit", name)
			}
		}
		if entries, err := os.ReadDir(dir); err != nil || len(entries) != 1 {
			t.Fatalf("leaked files: %v, %v", entries, err)
		}
	}
}

// Optional Windows smoke test with the pinned public kit. Only lists USB
// devices. It never starts an attachment session or installs a driver.
func TestReleasedKitSetup(t *testing.T) {
	path := os.Getenv("REIMS_TEST_USB_KIT")
	if path == "" {
		t.Skip("set REIMS_TEST_USB_KIT to the full preview ZIP")
	}
	p, h := testSetup(t)
	runCommand(t, p, "scan")
	if err := os.Link(path, h.req.Dest); err != nil {
		t.Fatal(err)
	}
	progress(t, p, "1", "done")
	deadline := time.Now().Add(90 * time.Second)
	for {
		got := runCommand(t, p, "status")
		if !got.Setup.busy() && !got.Scanning {
			if !got.Ready || got.ScanError != "" || filepath.Base(got.Path) != "Windows-USB" {
				t.Fatalf("setup or scan failed: %+v", got)
			}
			t.Logf("enumerated %d devices", len(got.Devices))
			if _, err := os.Stat(h.req.Dest); !os.IsNotExist(err) {
				t.Fatal("download not cleaned up")
			}
			p = &plugin{host: h}
			if again := runCommand(t, p, "scan"); !again.Ready || again.Path != got.Path || h.starts != 1 {
				t.Fatal("did not reuse the saved helper")
			}
			for runCommand(t, p, "status").Scanning && time.Now().Before(deadline) {
				time.Sleep(100 * time.Millisecond)
			}
			if last := runCommand(t, p, "status"); last.Scanning || last.ScanError != "" {
				t.Fatal("second scan failed")
			}
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("setup timed out")
		}
		time.Sleep(100 * time.Millisecond)
	}
}
