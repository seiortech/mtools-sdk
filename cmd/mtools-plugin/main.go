package main

import (
	"archive/zip"
	"compress/flate"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/seiortech/mtools-sdk/bundle"
	"github.com/seiortech/mtools-sdk/pluginapi"
)

func main() {
	if len(os.Args) < 2 {
		printUsage()
		os.Exit(1)
	}

	var err error
	switch os.Args[1] {
	case "keygen":
		err = runKeygen(os.Args[2:])
	case "pack":
		err = runPack(os.Args[2:])
	case "verify":
		err = runVerify(os.Args[2:])
	default:
		printUsage()
		os.Exit(1)
	}

	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}
}

func printUsage() {
	fmt.Println("Usage: mtools-plugin <command> [arguments]")
	fmt.Println("Commands:")
	fmt.Println("  keygen   Generate an Ed25519 signing keypair")
	fmt.Println("  pack     Package and sign an external plugin into a .zip bundle")
	fmt.Println("  verify   Verify a signed plugin bundle")
}

func runKeygen(args []string) error {
	fs := flag.NewFlagSet("keygen", flag.ExitOnError)
	outDir := fs.String("out", ".", "Directory to write key files")
	_ = fs.Parse(args)

	if err := os.MkdirAll(*outDir, 0700); err != nil {
		return fmt.Errorf("create output directory: %w", err)
	}

	public, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return fmt.Errorf("generate keypair: %w", err)
	}

	privBase64 := base64.StdEncoding.EncodeToString(private)
	pubBase64 := base64.StdEncoding.EncodeToString(public)

	privPath := filepath.Join(*outDir, "key.priv")
	pubPath := filepath.Join(*outDir, "key.pub")

	if err := os.WriteFile(privPath, []byte(privBase64+"\n"), 0600); err != nil {
		return fmt.Errorf("write private key: %w", err)
	}
	if err := os.WriteFile(pubPath, []byte(pubBase64+"\n"), 0644); err != nil {
		return fmt.Errorf("write public key: %w", err)
	}

	sum := sha256.Sum256(public)
	fingerprint := hex.EncodeToString(sum[:])

	fmt.Printf("Wrote private key: %s\n", privPath)
	fmt.Printf("Wrote public key:  %s\n", pubPath)
	fmt.Printf("Publisher fingerprint (SHA-256): %s\n", fingerprint)
	return nil
}

func runPack(args []string) error {
	fs := flag.NewFlagSet("pack", flag.ExitOnError)
	manifestPath := fs.String("manifest", "manifest.json", "Path to manifest.json")
	keyPath := fs.String("key", "key.priv", "Path to private key file")
	surfacesPath := fs.String("surfaces", "surfaces.json", "Path to surfaces.json (optional)")
	iconPath := fs.String("icon", "", "Path to optional icon.svg (auto-detected next to manifest.json if omitted)")
	binPath := fs.String("bin", "", "Path to entry executable binary (optional override)")
	platform := fs.String("platform", "", "Target platform, e.g. darwin-arm64 (defaults to manifest or host)")
	version := fs.String("version", "", "Override manifest version (optional leading 'v' stripped)")
	outFile := fs.String("out", "", "Output zip file path (required)")
	_ = fs.Parse(args)

	surfacesExplicit := false
	iconExplicit := false
	fs.Visit(func(f *flag.Flag) {
		switch f.Name {
		case "surfaces":
			surfacesExplicit = true
		case "icon":
			iconExplicit = true
		}
	})

	if *outFile == "" {
		return errors.New("-out is required")
	}

	// Read and decode private key
	keyData, err := os.ReadFile(*keyPath)
	if err != nil {
		return fmt.Errorf("read private key: %w", err)
	}
	privBytes, err := base64.StdEncoding.DecodeString(string(keyData))
	if err != nil || len(privBytes) != ed25519.PrivateKeySize {
		// Try raw bytes if not base64
		if len(keyData) == ed25519.PrivateKeySize {
			privBytes = keyData
		} else {
			return fmt.Errorf("invalid ed25519 private key in %s", *keyPath)
		}
	}
	privateKey := ed25519.PrivateKey(privBytes)
	publicKey := privateKey.Public().(ed25519.PublicKey)

	// Read and validate manifest
	manifestData, err := os.ReadFile(*manifestPath)
	if err != nil {
		return fmt.Errorf("read manifest: %w", err)
	}
	var m pluginapi.Manifest
	if err := json.Unmarshal(manifestData, &m); err != nil {
		return fmt.Errorf("parse manifest: %w", err)
	}
	if *version != "" {
		m.Version = strings.TrimPrefix(strings.TrimSpace(*version), "v")
	}

	if *platform != "" {
		m.Platform = *platform
	} else if m.Platform == "" {
		m.Platform = runtime.GOOS + "-" + runtime.GOARCH
	}
	if m.Entry.Kind == "" {
		m.Entry.Kind = "sidecar"
	}
	if m.Entry.Protocol == "" {
		m.Entry.Protocol = pluginapi.Protocol
	}
	if m.Entry.Path == "" {
		m.Entry.Path = "bin/tool"
	}
	if err := validPayloadPath(m.Entry.Path); err != nil {
		return err
	}
	if m.Files == nil {
		m.Files = make(map[string]pluginapi.FileInfo)
	}

	m.Publisher.PublicKey = base64.StdEncoding.EncodeToString(publicKey)

	baseDir := filepath.Dir(*manifestPath)
	payloads := make(map[string][]byte)

	// Handle explicit binary override if provided
	if *binPath != "" {
		bData, err := os.ReadFile(*binPath)
		if err != nil {
			return fmt.Errorf("read entry binary %s: %w", *binPath, err)
		}
		bSum := sha256.Sum256(bData)
		m.Files[m.Entry.Path] = pluginapi.FileInfo{
			SHA256:     hex.EncodeToString(bSum[:]),
			Size:       int64(len(bData)),
			Executable: true,
		}
		payloads[m.Entry.Path] = bData
	}

	// Check declared files and compute hashes
	for relPath, info := range m.Files {
		if err := validPayloadPath(relPath); err != nil {
			return err
		}
		if relPath == pluginapi.SurfaceFile || (iconExplicit && relPath == pluginapi.IconFile) || (*binPath != "" && relPath == m.Entry.Path) {
			continue
		}
		fullPath := filepath.Join(baseDir, filepath.FromSlash(relPath))
		data, err := os.ReadFile(fullPath)
		if err != nil {
			return fmt.Errorf("read declared payload %s: %w", relPath, err)
		}
		sum := sha256.Sum256(data)
		actualSHA := hex.EncodeToString(sum[:])
		if info.SHA256 != "" && info.SHA256 != actualSHA {
			return fmt.Errorf("hash mismatch for %s: manifest has %s, file has %s", relPath, info.SHA256, actualSHA)
		}
		info.SHA256 = actualSHA
		info.Size = int64(len(data))
		m.Files[relPath] = info
		payloads[relPath] = data
	}

	// Auto-inventory i18n/*.json files when present in the plugin directory
	if matches, err := filepath.Glob(filepath.Join(baseDir, "i18n", "*.json")); err == nil {
		for _, fullPath := range matches {
			relPath := "i18n/" + filepath.Base(fullPath)
			if _, exists := payloads[relPath]; exists {
				continue
			}
			data, err := os.ReadFile(fullPath)
			if err != nil {
				return fmt.Errorf("read locale file %s: %w", relPath, err)
			}
			sum := sha256.Sum256(data)
			m.Files[relPath] = pluginapi.FileInfo{
				SHA256:     hex.EncodeToString(sum[:]),
				Size:       int64(len(data)),
				Executable: false,
			}
			payloads[relPath] = data
		}
	}

	// Check optional icon.svg
	if !iconExplicit {
		if existingIcon, ok := payloads[pluginapi.IconFile]; ok {
			if err := pluginapi.ValidateIconSVG(existingIcon); err != nil {
				return fmt.Errorf("invalid %s: %w", pluginapi.IconFile, err)
			}
			if info := m.Files[pluginapi.IconFile]; info.Executable {
				return fmt.Errorf("%s must not be executable", pluginapi.IconFile)
			}
		} else {
			defaultIcon := filepath.Join(baseDir, pluginapi.IconFile)
			iData, err := os.ReadFile(defaultIcon)
			if err != nil {
				if !errors.Is(err, os.ErrNotExist) {
					return fmt.Errorf("read icon %s: %w", defaultIcon, err)
				}
			} else {
				if err := pluginapi.ValidateIconSVG(iData); err != nil {
					return fmt.Errorf("invalid %s: %w", defaultIcon, err)
				}
				sum := sha256.Sum256(iData)
				m.Files[pluginapi.IconFile] = pluginapi.FileInfo{
					SHA256:     hex.EncodeToString(sum[:]),
					Size:       int64(len(iData)),
					Executable: false,
				}
				payloads[pluginapi.IconFile] = iData
			}
		}
	} else {
		iData, err := os.ReadFile(*iconPath)
		if err != nil {
			return fmt.Errorf("read icon %s: %w", *iconPath, err)
		}
		if err := pluginapi.ValidateIconSVG(iData); err != nil {
			return fmt.Errorf("invalid %s: %w", *iconPath, err)
		}
		sum := sha256.Sum256(iData)
		m.Files[pluginapi.IconFile] = pluginapi.FileInfo{
			SHA256:     hex.EncodeToString(sum[:]),
			Size:       int64(len(iData)),
			Executable: false,
		}
		payloads[pluginapi.IconFile] = iData
	}

	// Check optional surfaces.json
	if *surfacesPath != "" {
		sData, err := os.ReadFile(*surfacesPath)
		if err != nil {
			if surfacesExplicit || !errors.Is(err, os.ErrNotExist) {
				return fmt.Errorf("read surfaces %s: %w", *surfacesPath, err)
			}
		} else {
			sum := sha256.Sum256(sData)
			m.Files[pluginapi.SurfaceFile] = pluginapi.FileInfo{
				SHA256:     hex.EncodeToString(sum[:]),
				Size:       int64(len(sData)),
				Executable: false,
			}
			payloads[pluginapi.SurfaceFile] = sData
			if _, err := pluginapi.DecodeSurfaces(sData, m); err != nil {
				return fmt.Errorf("invalid surfaces.json: %w", err)
			}
		}
	}

	if err := m.Validate(); err != nil {
		return fmt.Errorf("invalid manifest: %w", err)
	}

	// Canonical manifest bytes
	canonicalManifest, err := json.Marshal(m)
	if err != nil {
		return err
	}
	signature := ed25519.Sign(privateKey, canonicalManifest)

	payloads["manifest.json"] = canonicalManifest
	payloads["SIGNATURE"] = signature

	// Write ZIP
	if err := os.MkdirAll(filepath.Dir(*outFile), 0755); err != nil && filepath.Dir(*outFile) != "." {
		return err
	}
	zipFile, err := os.Create(*outFile)
	if err != nil {
		return fmt.Errorf("create bundle file: %w", err)
	}
	zw := zip.NewWriter(zipFile)
	zw.RegisterCompressor(zip.Deflate, func(out io.Writer) (io.WriteCloser, error) {
		return flate.NewWriter(out, flate.BestCompression)
	})

	for _, name := range slices.Sorted(maps.Keys(payloads)) {
		data := payloads[name]
		header := &zip.FileHeader{
			Name:   name,
			Method: zip.Deflate,
		}
		header.SetMode(0644)
		if info, ok := m.Files[name]; ok && info.Executable {
			header.SetMode(0755)
		}
		w, err := zw.CreateHeader(header)
		if err != nil {
			_ = zipFile.Close()
			return err
		}
		if _, err := w.Write(data); err != nil {
			_ = zipFile.Close()
			return err
		}
	}

	if err := zw.Close(); err != nil {
		_ = zipFile.Close()
		return err
	}
	if err := zipFile.Close(); err != nil {
		return err
	}

	fmt.Printf("Created signed bundle: %s\n", *outFile)
	return nil
}

func validPayloadPath(relPath string) error {
	if !pluginapi.ValidBundlePath(relPath) {
		return fmt.Errorf("invalid bundle path %q", relPath)
	}
	lower := strings.ToLower(relPath)
	if lower == "manifest.json" || lower == "signature" {
		return fmt.Errorf("reserved metadata path %q cannot be used as payload", relPath)
	}
	return nil
}

func runVerify(args []string) error {
	fs := flag.NewFlagSet("verify", flag.ExitOnError)
	bundlePath := fs.String("bundle", "", "Path to .zip bundle (required)")
	platform := fs.String("platform", runtime.GOOS+"-"+runtime.GOARCH, "Expected target platform")
	_ = fs.Parse(args)

	if *bundlePath == "" && fs.NArg() > 0 {
		*bundlePath = fs.Arg(0)
	}
	if *bundlePath == "" {
		return errors.New("bundle path is required")
	}

	f, err := os.Open(*bundlePath)
	if err != nil {
		return fmt.Errorf("open bundle: %w", err)
	}
	defer f.Close()

	b, err := bundle.InspectBundle(context.Background(), f, *platform)
	if err != nil {
		return fmt.Errorf("bundle verification failed: %w", err)
	}

	m := b.Manifest()
	fmt.Println("✓ Bundle is valid and signature is verified")
	fmt.Printf("Plugin ID:    %s\n", m.ID)
	fmt.Printf("Name:         %s\n", m.Name)
	fmt.Printf("Version:      %s\n", m.Version)
	fmt.Printf("Publisher:    %s\n", m.Publisher.Name)
	fmt.Printf("Fingerprint:  %s\n", b.Fingerprint())
	fmt.Printf("Digest:       %s\n", b.Digest())
	fmt.Printf("Capabilities: %v\n", m.Capabilities)
	return nil
}
