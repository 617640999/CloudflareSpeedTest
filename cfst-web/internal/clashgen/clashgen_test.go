package clashgen

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const sampleTemplate = `p: &p
  { name: "CF-VLESS-WS", type: vless, server: 617.us.ci, port: 443, uuid: test, tls: true, network: ws }
proxies:
  - { name: "CF-VLESS-WS", type: vless, server: 617.us.ci, port: 443, uuid: test, tls: true, network: ws }
  - {<<: *p, name: "Cloudflare-1", server: 1.2.3.4}
proxy-groups:
  - name: Cloudflare
    type: select
    proxies: [Cloudflare-1, DIRECT]
  - name: Cloudflare-load-balance
    type: load-balance
    proxies: [Cloudflare-1]
  - name: Cloudflare-Select
    type: select
    proxies: [Cloudflare-1]
  - name: proxy
    type: select
    proxies: [CF-VLESS-WS, DIRECT]
`

func TestGenerateRealTemplate(t *testing.T) {
	src := filepath.Join("..", "..", DefaultTemplate)
	data, err := os.ReadFile(src)
	if os.IsNotExist(err) {
		t.Skip("dev.yaml not found")
	}
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	templatePath := filepath.Join(dir, DefaultTemplate)
	if err := os.WriteFile(templatePath, data, 0o644); err != nil {
		t.Fatal(err)
	}
	ips := []string{"10.0.0.1", "10.0.0.2", "10.0.0.3", "10.0.0.4", "10.0.0.5", "10.0.0.6", "10.0.0.7", "10.0.0.8", "10.0.0.9", "10.0.0.10"}
	generated, err := Generate(templatePath, 10, ips)
	if err != nil {
		t.Fatal(err)
	}
	out, err := os.ReadFile(generated.Path)
	if err != nil {
		t.Fatal(err)
	}
	text := string(out)
	for _, want := range []string{"*p", `name: "Cloudflare-1"`, `name: "Cloudflare-10"`, "server: 10.0.0.10"} {
		if !strings.Contains(text, want) {
			t.Errorf("output missing %q", want)
		}
	}
}

func TestGenerate(t *testing.T) {
	dir := t.TempDir()
	templatePath := filepath.Join(dir, DefaultTemplate)
	if err := os.WriteFile(templatePath, []byte(sampleTemplate), 0o644); err != nil {
		t.Fatal(err)
	}

	generated, err := Generate(templatePath, 5, []string{"10.0.0.1", "10.0.0.2"})
	if err != nil {
		t.Fatal(err)
	}
	if generated.Count != 2 {
		t.Fatalf("count = %d, want 2", generated.Count)
	}
	if filepath.Dir(generated.Path) != dir {
		t.Fatalf("output dir = %s, want %s", filepath.Dir(generated.Path), dir)
	}

	out, err := os.ReadFile(generated.Path)
	if err != nil {
		t.Fatal(err)
	}
	text := string(out)
	for _, want := range []string{
		"<<: *p",
		`name: "Cloudflare-1"`,
		`name: "Cloudflare-2"`,
		"server: 10.0.0.1",
		"server: 10.0.0.2",
		"Cloudflare-1",
		"Cloudflare-2",
		"CF-VLESS-WS",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("output missing %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "1.2.3.4") {
		t.Errorf("old Cloudflare proxy was not removed:\n%s", text)
	}
	if strings.Contains(text, "Cloudflare-3") {
		t.Errorf("unexpected Cloudflare-3:\n%s", text)
	}
	if strings.Contains(text, "!!merge") {
		t.Errorf("unexpected explicit merge tag:\n%s", text)
	}
	if !strings.Contains(text, "{<<: *p") {
		t.Errorf("expected flow-style anchor merge:\n%s", text)
	}

	original, err := os.ReadFile(templatePath)
	if err != nil {
		t.Fatal(err)
	}
	if string(original) != sampleTemplate {
		t.Errorf("template file was modified")
	}
}
