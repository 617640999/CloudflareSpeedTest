package runner

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"cfst-web/internal/config"
)

func TestGenerateClashConfig(t *testing.T) {
	src := filepath.Join("..", "..", "dev.yaml")
	data, err := os.ReadFile(src)
	if os.IsNotExist(err) {
		t.Skip("dev.yaml not found")
	}
	if err != nil {
		t.Fatal(err)
	}

	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "dev.yaml"), data, 0o644); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)

	r := &Runner{}
	cfg := &config.Config{ClashTopN: 3}
	result := &Result{Items: []ResultItem{
		{IP: "10.0.0.1", DownloadSpeed: 10},
		{IP: "10.0.0.0", DownloadSpeed: 0},
		{IP: "10.0.0.2", DownloadSpeed: 8},
		{IP: "10.0.0.1", DownloadSpeed: 7},
		{IP: "10.0.0.3", DownloadSpeed: 6},
	}}

	r.generateClashConfig(cfg, result)
	if result.ClashFile == "" {
		t.Fatalf("ClashFile empty, warning=%q", result.Warning)
	}
	if result.ClashCount != 3 {
		t.Fatalf("ClashCount = %d, want 3", result.ClashCount)
	}
	out, err := os.ReadFile(result.ClashFile)
	if err != nil {
		t.Fatal(err)
	}
	text := string(out)
	for _, want := range []string{`name: "Cloudflare-1"`, `name: "Cloudflare-2"`, `name: "Cloudflare-3"`, "server: 10.0.0.3"} {
		if !strings.Contains(text, want) {
			t.Errorf("output missing %q", want)
		}
	}
	if strings.Contains(text, "10.0.0.0") {
		t.Errorf("zero-speed IP should be skipped:\n%s", text)
	}
	if strings.Count(text, "server: 10.0.0.1") != 1 {
		t.Errorf("duplicate IP was not deduplicated:\n%s", text)
	}
}
