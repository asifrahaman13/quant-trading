package main

import (
	"bytes"
	"html/template"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/renderer/html"
)

// DocsLoader handles loading and parsing markdown documentation.
type DocsLoader struct {
	docsDir    string
	rootDir    string
	md         goldmark.Markdown
	Docs       map[string]*DocPage
	Navigation []NavCategory
}

// NewDocsLoader creates a new documentation loader.
func NewDocsLoader(docsDir, rootDir string) *DocsLoader {
	return &DocsLoader{
		docsDir: docsDir,
		rootDir: rootDir,
		md: goldmark.New(
			goldmark.WithExtensions(extension.GFM, extension.Table),
			goldmark.WithParserOptions(parser.WithAutoHeadingID()),
			goldmark.WithRendererOptions(html.WithUnsafe()),
		),
		Docs: make(map[string]*DocPage),
	}
}

// Load loads all documentation files.
func (l *DocsLoader) Load() error {
	l.Docs = make(map[string]*DocPage)

	// Load root markdown files
	rootFiles := []string{"README.md", "CONTRIBUTING.md", "CHANGELOG.md", "SECURITY.md"}
	for _, f := range rootFiles {
		path := filepath.Join(l.rootDir, f)
		if _, err := os.Stat(path); err == nil {
			if err := l.loadDocFile(path, "General"); err != nil {
				log.Printf("Warning: failed to load %s: %v", f, err)
			}
		}
	}

	// Load docs directory
	err := filepath.WalkDir(l.docsDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !strings.HasSuffix(path, ".md") {
			return nil
		}
		return l.loadDocFile(path, l.categorizeDoc(path))
	})
	if err != nil && !os.IsNotExist(err) {
		return err
	}

	l.buildNavigation()
	return nil
}

func (l *DocsLoader) loadDocFile(path, category string) error {
	content, err := os.ReadFile(path)
	if err != nil {
		return err
	}

	var buf bytes.Buffer
	if err := l.md.Convert(content, &buf); err != nil {
		return err
	}

	title := extractTitle(content)
	slug := pathToSlug(path)

	l.Docs[slug] = &DocPage{
		Title:    title,
		Slug:     slug,
		Category: category,
		Content:  template.HTML(buf.String()),
		Path:     path,
	}

	return nil
}

func extractTitle(content []byte) string {
	lines := strings.Split(string(content), "\n")
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "# ") {
			return strings.TrimPrefix(line, "# ")
		}
	}
	return "Untitled"
}

func pathToSlug(path string) string {
	slug := strings.TrimSuffix(filepath.Base(path), ".md")
	slug = strings.ToLower(slug)
	slug = regexp.MustCompile(`[^a-z0-9-]`).ReplaceAllString(slug, "-")
	return slug
}

func (l *DocsLoader) categorizeDoc(path string) string {
	name := filepath.Base(path)
	switch {
	case strings.HasPrefix(name, "smc-"):
		return "SMC Strategy"
	case strings.HasPrefix(name, "architecture"):
		return "Architecture"
	case strings.HasPrefix(name, "multi-"):
		return "Configuration"
	default:
		return "General"
	}
}

func (l *DocsLoader) buildNavigation() {
	categoryMap := make(map[string][]NavItem)
	categoryOrder := []string{"General", "Architecture", "SMC Strategy", "Configuration"}

	for slug, doc := range l.Docs {
		categoryMap[doc.Category] = append(categoryMap[doc.Category], NavItem{
			Title: doc.Title,
			Slug:  slug,
			Path:  doc.Path,
		})
	}

	for cat := range categoryMap {
		sort.Slice(categoryMap[cat], func(i, j int) bool {
			return categoryMap[cat][i].Title < categoryMap[cat][j].Title
		})
	}

	l.Navigation = nil
	for _, cat := range categoryOrder {
		if items, ok := categoryMap[cat]; ok && len(items) > 0 {
			l.Navigation = append(l.Navigation, NavCategory{Name: cat, Items: items})
		}
	}
}

// Search searches documentation for a query string.
func (l *DocsLoader) Search(query string) []map[string]string {
	query = strings.ToLower(query)
	var results []map[string]string

	for slug, doc := range l.Docs {
		if strings.Contains(strings.ToLower(doc.Title), query) ||
			strings.Contains(strings.ToLower(string(doc.Content)), query) {
			results = append(results, map[string]string{
				"title": doc.Title,
				"slug":  slug,
			})
		}
	}

	return results
}
