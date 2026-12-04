// Package clashgen 读取 Clash 配置模板，把测速优选结果写入 proxies 和 proxy-groups，
// 并输出为带时间戳的新 YAML 文件（不修改原模板）。
package clashgen

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"time"

	"gopkg.in/yaml.v3"
)

const (
	// DefaultTemplate 默认的 Clash 配置模板文件名。
	DefaultTemplate = "dev.yaml"
	// DefaultTopN 默认生成的节点数量。
	DefaultTopN = 10
)

var cloudflareNameRe = regexp.MustCompile(`^Cloudflare-\d+$`)

var targetGroups = map[string]bool{
	"Cloudflare":              true,
	"Cloudflare-load-balance": true,
	"Cloudflare-Select":       true,
}

// Generated 描述一次生成结果。
type Generated struct {
	Path  string `json:"path"`
	Count int    `json:"count"`
}

// Generate 读取 templatePath，按顺序取 ips 前 topN 个生成 Cloudflare-n 节点，
// 替换 proxies 与指定分组中的旧节点，输出到模板同目录的 yyyyMMddHHmmss.yaml。
func Generate(templatePath string, topN int, ips []string) (*Generated, error) {
	if topN <= 0 {
		topN = DefaultTopN
	}
	if len(ips) == 0 {
		return nil, fmt.Errorf("测速结果为空，未生成 Clash 配置")
	}
	n := len(ips)
	if n > topN {
		n = topN
	}
	ips = ips[:n]

	data, err := os.ReadFile(templatePath)
	if err != nil {
		return nil, fmt.Errorf("读取模板 %s 失败: %w", templatePath, err)
	}

	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("解析模板 YAML 失败: %w", err)
	}
	root := documentRoot(&doc)
	if root == nil || root.Kind != yaml.MappingNode {
		return nil, fmt.Errorf("模板 %s 的根节点不是 YAML 映射", templatePath)
	}

	anchor := findAnchor(&doc, "p")
	if anchor == nil {
		return nil, fmt.Errorf("模板 %s 中未找到锚点 &p", templatePath)
	}

	proxies := findMapValue(root, "proxies")
	if proxies == nil || proxies.Kind != yaml.SequenceNode {
		return nil, fmt.Errorf("模板 %s 中未找到 proxies 数组", templatePath)
	}

	proxies.Content = removeGeneratedProxies(proxies.Content)
	names := make([]string, 0, n)
	for i, ip := range ips {
		name := fmt.Sprintf("Cloudflare-%d", i+1)
		names = append(names, name)
		proxies.Content = append(proxies.Content, newProxyNode(anchor, name, ip))
	}

	groups := findMapValue(root, "proxy-groups")
	if groups == nil || groups.Kind != yaml.SequenceNode {
		return nil, fmt.Errorf("模板 %s 中未找到 proxy-groups 数组", templatePath)
	}
	for _, g := range groups.Content {
		if g.Kind != yaml.MappingNode {
			continue
		}
		nameNode := findMapValue(g, "name")
		if nameNode == nil || !targetGroups[nameNode.Value] {
			continue
		}
		groupProxies := findMapValue(g, "proxies")
		if groupProxies == nil {
			groupProxies = &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
			g.Content = append(g.Content, stringNode("proxies"), groupProxies)
		}
		if groupProxies.Kind != yaml.SequenceNode {
			continue
		}
		groupProxies.Content = removeGeneratedNames(groupProxies.Content)
		for _, name := range names {
			groupProxies.Content = append(groupProxies.Content, stringNode(name))
		}
	}

	out, err := marshalDocument(&doc)
	if err != nil {
		return nil, fmt.Errorf("生成 YAML 失败: %w", err)
	}

	dir := filepath.Dir(templatePath)
	base := time.Now().Format("20060102150405")
	outPath := filepath.Join(dir, base+".yaml")
	for i := 1; ; i++ {
		if _, err := os.Stat(outPath); os.IsNotExist(err) {
			break
		}
		outPath = filepath.Join(dir, fmt.Sprintf("%s-%d.yaml", base, i))
	}
	if err := writeFileAtomic(outPath, out); err != nil {
		return nil, err
	}
	return &Generated{Path: outPath, Count: n}, nil
}

func documentRoot(doc *yaml.Node) *yaml.Node {
	if doc == nil || len(doc.Content) == 0 {
		return nil
	}
	if doc.Kind == yaml.DocumentNode {
		return doc.Content[0]
	}
	return doc
}

func findMapValue(mapping *yaml.Node, key string) *yaml.Node {
	if mapping == nil || mapping.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i+1 < len(mapping.Content); i += 2 {
		if mapping.Content[i].Value == key {
			return mapping.Content[i+1]
		}
	}
	return nil
}

func findAnchor(node *yaml.Node, name string) *yaml.Node {
	if node == nil {
		return nil
	}
	if node.Anchor == name {
		return node
	}
	for _, child := range node.Content {
		if found := findAnchor(child, name); found != nil {
			return found
		}
	}
	return nil
}

func removeGeneratedProxies(nodes []*yaml.Node) []*yaml.Node {
	out := nodes[:0]
	for _, node := range nodes {
		if node.Kind == yaml.MappingNode {
			if name := findMapValue(node, "name"); name != nil && cloudflareNameRe.MatchString(name.Value) {
				continue
			}
		}
		out = append(out, node)
	}
	return out
}

func removeGeneratedNames(nodes []*yaml.Node) []*yaml.Node {
	out := nodes[:0]
	for _, node := range nodes {
		if node.Kind == yaml.ScalarNode && cloudflareNameRe.MatchString(node.Value) {
			continue
		}
		out = append(out, node)
	}
	return out
}

func newProxyNode(anchor *yaml.Node, name, server string) *yaml.Node {
	mergeKey := &yaml.Node{Kind: yaml.ScalarNode, Value: "<<"}
	mergeValue := &yaml.Node{Kind: yaml.AliasNode, Value: anchor.Anchor, Alias: anchor}
	return &yaml.Node{
		Kind:  yaml.MappingNode,
		Tag:   "!!map",
		Style: yaml.FlowStyle,
		Content: []*yaml.Node{
			mergeKey,
			mergeValue,
			stringNode("name"),
			quotedStringNode(name),
			stringNode("server"),
			stringNode(server),
		},
	}
}

func stringNode(value string) *yaml.Node {
	return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: value}
}

func quotedStringNode(value string) *yaml.Node {
	return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: value, Style: yaml.DoubleQuotedStyle}
}

func marshalDocument(doc *yaml.Node) ([]byte, error) {
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(doc); err != nil {
		return nil, err
	}
	if err := enc.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func writeFileAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, ".cfst-clash-*.yaml")
	if err != nil {
		return fmt.Errorf("创建临时文件失败: %w", err)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("写入临时文件失败: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("关闭临时文件失败: %w", err)
	}
	if err := os.Chmod(tmpName, 0o644); err != nil {
		return fmt.Errorf("设置文件权限失败: %w", err)
	}
	if err := os.Rename(tmpName, path); err != nil {
		return fmt.Errorf("保存 %s 失败: %w", path, err)
	}
	return nil
}
