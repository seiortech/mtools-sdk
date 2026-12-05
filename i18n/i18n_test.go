package i18n

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCatalogTranslatorAndDynamicJSON(t *testing.T) {
	dir := t.TempDir()
	jaJSON := `{
		"meta": {
			"code": "ja",
			"name": "日本語",
			"author": "Community Translator"
		},
		"strings": {
			"greeting": "こんにちは %s"
		}
	}`
	if err := os.WriteFile(filepath.Join(dir, "ja.json"), []byte(jaJSON), 0644); err != nil {
		t.Fatal(err)
	}

	cat := NewCatalog()
	var tr Translator = cat
	if err := cat.LoadBytes("en.json", []byte(`{"meta":{"code":"en","name":"English","author":"Core"},"strings":{"greeting":"Hello %s","only_en":"English only"}}`)); err != nil {
		t.Fatal(err)
	}
	if err := cat.LoadDir(dir); err != nil {
		t.Fatal(err)
	}

	avail := tr.Available()
	if len(avail) != 2 {
		t.Fatalf("expected 2 available languages, got %d", len(avail))
	}
	if avail[0].Code != LangEN || avail[1].Code != "ja" || avail[1].Name != "日本語" || avail[1].Author != "Community Translator" {
		t.Fatalf("unexpected available metadata: %+v", avail)
	}

	if got := tr.Tf("ja", "greeting", "mtools"); got != "こんにちは mtools" {
		t.Fatalf("expected Japanese greeting, got %q", got)
	}
	if got := tr.T("ja", "only_en"); got != "English only" {
		t.Fatalf("expected English fallback, got %q", got)
	}
	if got := tr.T("ja", "unknown.key"); got != "unknown.key" {
		t.Fatalf("expected key fallback, got %q", got)
	}
}

func TestNormalizeLangBoundariesAndSafety(t *testing.T) {
	cases := []struct {
		raw  string
		want Lang
	}{
		{"", LangEN},
		{"id", LangID},
		{"id-ID", LangID},
		{"id_ID.UTF-8", LangID},
		{"indonesian", LangID},
		{"ido", Lang("ido")},
		{"en", LangEN},
		{"en_US.UTF-8", LangEN},
		{"english", LangEN},
		{"eng", Lang("eng")},
		{"../en", ""},
		{"id/foo", ""},
		{"id\\bar", ""},
		{"id\x00", ""},
		{".hidden", ""},
		{"sr@latin", Lang("sr")},
		{"-en", ""},
		{"_id", ""},
		{"@ja", ""},
	}
	for _, tc := range cases {
		if got := NormalizeLang(tc.raw); got != tc.want {
			t.Errorf("NormalizeLang(%q) = %q, want %q", tc.raw, got, tc.want)
		}
	}
}

func TestLoadBytesPreservesExistingMetaName(t *testing.T) {
	cat := NewCatalog()
	if err := cat.LoadBytes("en.json", []byte(`{"meta":{"code":"en","name":"English"},"strings":{"a":"A"}}`)); err != nil {
		t.Fatal(err)
	}
	if err := cat.LoadBytes("en.json", []byte(`{"meta":{"code":"en"},"strings":{"b":"B"}}`)); err != nil {
		t.Fatal(err)
	}
	if got := cat.DisplayName(LangEN); got != "English" {
		t.Fatalf("expected existing Meta.Name 'English' preserved, got %q", got)
	}
	if got := cat.T(LangEN, "b"); got != "B" {
		t.Fatalf("expected merged key 'b' = 'B', got %q", got)
	}
}

func TestLoadDirSkipsMalformedAndBoundsFiles(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "bad.json"), []byte(`{not valid json`), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "fr.json"), []byte(`{"meta":{"code":"fr","name":"Français"},"strings":{"hi":"Bonjour"}}`), 0644); err != nil {
		t.Fatal(err)
	}
	cat := NewCatalog()
	if err := cat.LoadDir(dir); err != nil {
		t.Fatalf("LoadDir should skip malformed files, got error: %v", err)
	}
	if got := cat.T("fr", "hi"); got != "Bonjour" {
		t.Fatalf("expected valid locale loaded despite malformed sibling, got %q", got)
	}

	// Missing directory returns nil.
	if err := NewCatalog().LoadDir(filepath.Join(t.TempDir(), "does-not-exist")); err != nil {
		t.Fatalf("LoadDir missing dir: expected nil, got %v", err)
	}

	// Non-regular dir.json subdirectory is skipped.
	subDir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(subDir, "dir.json"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(subDir, "es.json"), []byte(`{"meta":{"code":"es","name":"Español"},"strings":{"hi":"Hola"}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	subCat := NewCatalog()
	if err := subCat.LoadDir(subDir); err != nil {
		t.Fatalf("LoadDir with dir.json subdirectory: %v", err)
	}
	if got := subCat.T("es", "hi"); got != "Hola" {
		t.Fatalf("expected es loaded when dir.json skipped, got %q", got)
	}

	// maxLocaleDirFiles (64-file cap).
	manyDir := t.TempDir()
	for i := 0; i < maxLocaleDirFiles+6; i++ {
		code := fmt.Sprintf("l%02d", i)
		body := fmt.Sprintf(`{"meta":{"code":%q},"strings":{"k":"v"}}`, code)
		if err := os.WriteFile(filepath.Join(manyDir, code+".json"), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	manyCat := NewCatalog()
	if err := manyCat.LoadDir(manyDir); err != nil {
		t.Fatalf("LoadDir many files: %v", err)
	}
	if got := len(manyCat.Available()); got != maxLocaleDirFiles {
		t.Fatalf("expected %d loaded locales (cap), got %d", maxLocaleDirFiles, got)
	}

	// maxLocaleDirTotalBytes (2 MiB aggregate cap).
	bigDir := t.TempDir()
	chunk := strings.Repeat("x", (maxLocaleDirTotalBytes/3)+1024)
	for i := 0; i < 4; i++ {
		code := fmt.Sprintf("b%d", i)
		body := fmt.Sprintf(`{"meta":{"code":%q},"strings":{"k":%q}}`, code, chunk)
		if err := os.WriteFile(filepath.Join(bigDir, code+".json"), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	bigCat := NewCatalog()
	if err := bigCat.LoadDir(bigDir); err != nil {
		t.Fatalf("LoadDir big files: %v", err)
	}
	if got := len(bigCat.Available()); got >= 4 || got == 0 {
		t.Fatalf("expected aggregate byte cap to stop before 4 files, got %d", got)
	}
}
