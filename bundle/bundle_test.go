package bundle

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/seiortech/mtools-sdk/pluginapi"
)

func buildSignedBundle(t *testing.T, platform string, extraEntries func(zw *zip.Writer)) ([]byte, pluginapi.Manifest) {
	t.Helper()

	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}

	payload := []byte("#!/bin/sh\necho ok\n")
	sum := sha256.Sum256(payload)

	m := pluginapi.Manifest{
		Schema:      1,
		ID:          "com.example.bundletest",
		Name:        "Bundle Test",
		Version:     "1.0.0",
		Description: "Test plugin",
		Platform:    platform,
		Publisher: pluginapi.Publisher{
			Name:      "Tester",
			PublicKey: base64.StdEncoding.EncodeToString(pub),
		},
		Capabilities: []pluginapi.Capability{pluginapi.Process},
		Entry: pluginapi.Entry{
			Kind:     "sidecar",
			Path:     "bin/tool",
			Protocol: pluginapi.Protocol,
		},
		Tools: []pluginapi.Tool{
			{ID: "run", Name: "Run", Category: "Test"},
		},
		Files: map[string]pluginapi.FileInfo{
			"bin/tool": {
				SHA256:     hex.EncodeToString(sum[:]),
				Size:       int64(len(payload)),
				Executable: true,
			},
		},
	}

	mBytes, err := json.Marshal(m)
	if err != nil {
		t.Fatalf("marshal manifest: %v", err)
	}
	sig := ed25519.Sign(priv, mBytes)

	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)

	writeEntry := func(name string, mode fs.FileMode, data []byte) {
		h := &zip.FileHeader{Name: name, Method: zip.Deflate}
		h.SetMode(mode)
		w, err := zw.CreateHeader(h)
		if err != nil {
			t.Fatalf("create zip header %s: %v", name, err)
		}
		if _, err := w.Write(data); err != nil {
			t.Fatalf("write zip entry %s: %v", name, err)
		}
	}

	writeEntry("manifest.json", 0644, mBytes)
	writeEntry("SIGNATURE", 0644, sig)
	writeEntry("bin/tool", 0755, payload)
	if extraEntries != nil {
		extraEntries(zw)
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("close zip: %v", err)
	}
	return buf.Bytes(), m
}

func TestInspectBundleArchiveSizeAndImmutability(t *testing.T) {
	data, _ := buildSignedBundle(t, "darwin-arm64", nil)
	vb, err := InspectBundle(context.Background(), bytes.NewReader(data), "darwin-arm64")
	if err != nil {
		t.Fatalf("InspectBundle: %v", err)
	}

	if got, want := vb.ArchiveSize(), len(data); got != want {
		t.Fatalf("ArchiveSize() = %d, want %d", got, want)
	}
	if vb.Digest() == "" || vb.Fingerprint() == "" {
		t.Fatalf("expected non-empty digest and fingerprint")
	}

	m1 := vb.Manifest()
	m1.Capabilities[0] = pluginapi.Network
	m1.Tools[0].Name = "Mutated"
	m1.Files["bin/tool"] = pluginapi.FileInfo{SHA256: "deadbeef", Size: 1}
	m1.Files["extra"] = pluginapi.FileInfo{SHA256: "deadbeef", Size: 1}

	m2 := vb.Manifest()
	if m2.Capabilities[0] != pluginapi.Process {
		t.Fatalf("Capabilities mutated: got %q", m2.Capabilities[0])
	}
	if m2.Tools[0].Name != "Run" {
		t.Fatalf("Tools mutated: got %q", m2.Tools[0].Name)
	}
	if _, exists := m2.Files["extra"]; exists {
		t.Fatalf("Files map mutated with extra key")
	}
	if m2.Files["bin/tool"].Size == 1 {
		t.Fatalf("Files entry mutated")
	}

	b1 := vb.ArchiveBytes()
	b1[0] ^= 0xff
	b2 := vb.ArchiveBytes()
	if !bytes.Equal(b2, data) {
		t.Fatalf("ArchiveBytes mutation leaked into VerifiedBundle")
	}
}

func TestVerifiedBundleNilReceivers(t *testing.T) {
	var vb *VerifiedBundle
	if m := vb.Manifest(); m.ID != "" || m.Capabilities != nil || m.Tools != nil || m.Files != nil {
		t.Fatalf("expected empty Manifest on nil receiver, got %+v", m)
	}
	if vb.Digest() != "" {
		t.Fatalf("expected empty Digest on nil receiver")
	}
	if vb.Fingerprint() != "" {
		t.Fatalf("expected empty Fingerprint on nil receiver")
	}
	if vb.ArchiveBytes() != nil {
		t.Fatalf("expected nil ArchiveBytes on nil receiver")
	}
	if vb.ArchiveSize() != 0 {
		t.Fatalf("expected 0 ArchiveSize on nil receiver")
	}
	if _, err := vb.OpenArchive(); !errors.Is(err, ErrBundle) {
		t.Fatalf("expected ErrBundle from OpenArchive on nil receiver, got %v", err)
	}
}

func TestInspectBundleRejections(t *testing.T) {
	t.Run("tampered signature", func(t *testing.T) {
		data, _ := buildSignedBundle(t, "linux-amd64", nil)
		zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
		if err != nil {
			t.Fatal(err)
		}
		var out bytes.Buffer
		zw := zip.NewWriter(&out)
		for _, f := range zr.File {
			rc, err := f.Open()
			if err != nil {
				t.Fatal(err)
			}
			var b bytes.Buffer
			if _, err := b.ReadFrom(rc); err != nil {
				t.Fatal(err)
			}
			_ = rc.Close()
			raw := b.Bytes()
			if f.Name == "SIGNATURE" {
				raw[0] ^= 0xff
			}
			h := &zip.FileHeader{Name: f.Name, Method: zip.Deflate}
			h.SetMode(f.Mode())
			w, err := zw.CreateHeader(h)
			if err != nil {
				t.Fatal(err)
			}
			_, _ = w.Write(raw)
		}
		_ = zw.Close()

		_, err = InspectBundle(context.Background(), bytes.NewReader(out.Bytes()), "linux-amd64")
		if !errors.Is(err, ErrSignature) {
			t.Fatalf("expected ErrSignature, got %v", err)
		}
	})

	t.Run("zip-slip path", func(t *testing.T) {
		data, _ := buildSignedBundle(t, "linux-amd64", func(zw *zip.Writer) {
			h := &zip.FileHeader{Name: "../escape", Method: zip.Deflate}
			h.SetMode(0644)
			w, err := zw.CreateHeader(h)
			if err != nil {
				t.Fatal(err)
			}
			_, _ = w.Write([]byte("bad"))
		})
		_, err := InspectBundle(context.Background(), bytes.NewReader(data), "linux-amd64")
		if !errors.Is(err, ErrBundle) {
			t.Fatalf("expected ErrBundle for zip-slip, got %v", err)
		}
	})

	t.Run("symlink entry", func(t *testing.T) {
		data, _ := buildSignedBundle(t, "linux-amd64", func(zw *zip.Writer) {
			h := &zip.FileHeader{Name: "bin/link", Method: zip.Deflate}
			h.SetMode(fs.ModeSymlink | 0777)
			w, err := zw.CreateHeader(h)
			if err != nil {
				t.Fatal(err)
			}
			_, _ = w.Write([]byte("/etc/passwd"))
		})
		_, err := InspectBundle(context.Background(), bytes.NewReader(data), "linux-amd64")
		if !errors.Is(err, ErrBundle) {
			t.Fatalf("expected ErrBundle for symlink, got %v", err)
		}
	})
}

func TestExtractAndErrors(t *testing.T) {
	data, _ := buildSignedBundle(t, "darwin-arm64", nil)
	vb, err := InspectBundle(context.Background(), bytes.NewReader(data), "darwin-arm64")
	if err != nil {
		t.Fatalf("InspectBundle: %v", err)
	}

	dir := t.TempDir()
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatalf("os.OpenRoot: %v", err)
	}
	defer root.Close()

	if err := vb.Extract(context.Background(), root); err != nil {
		t.Fatalf("Extract: %v", err)
	}
	got, err := os.ReadFile(filepath.Join(dir, "bin", "tool"))
	if err != nil {
		t.Fatalf("read extracted tool: %v", err)
	}
	if string(got) != "#!/bin/sh\necho ok\n" {
		t.Fatalf("unexpected extracted content: %q", got)
	}

	// Extracting again into the same root must fail without overwriting.
	if err := vb.Extract(context.Background(), root); err == nil {
		t.Fatalf("expected error on second Extract into non-empty root")
	}

	// Platform mismatch -> ErrCompatibility.
	if _, err := InspectBundle(context.Background(), bytes.NewReader(data), "linux-amd64"); !errors.Is(err, pluginapi.ErrCompatibility) {
		t.Fatalf("expected ErrCompatibility, got %v", err)
	}

	// Canceled context -> context.Canceled.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := InspectBundle(ctx, bytes.NewReader(data), "darwin-arm64"); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled from InspectBundle, got %v", err)
	}
	if err := vb.Extract(ctx, root); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled from Extract, got %v", err)
	}
}

func TestInspectBundleErrLimit(t *testing.T) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for i := 0; i <= pluginapi.MaxFiles+3; i++ {
		w, err := zw.Create("f_" + string(rune('a'+i%26)) + "_" + string(rune('a'+(i/26)%26)) + "_" + string(rune('a'+(i/676)%26)))
		if err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write([]byte("x"))
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := InspectBundle(context.Background(), bytes.NewReader(buf.Bytes()), "darwin-arm64"); !errors.Is(err, ErrLimit) {
		t.Fatalf("expected ErrLimit for excessive file count, got %v", err)
	}
}
