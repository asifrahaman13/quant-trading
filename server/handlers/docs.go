package handlers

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

// DocPage represents a documentation page.
type DocPage struct {
	Title    string
	Slug     string
	Category string
	Content  template.HTML
	Path     string
}

// NavItem represents a navigation item.
type NavItem struct {
	Title string
	Slug  string
	Path  string
}

// NavCategory represents a category of navigation items.
type NavCategory struct {
	Name  string
	Items []NavItem
}

// PageData is passed to the page template.
type PageData struct {
	Title      string
	Content    template.HTML
	Navigation []NavCategory
	CurrentDoc string
}

// DocsLoader handles loading and parsing markdown documentation.
type DocsLoader struct {
	docsDir    string
	rootDir    string
	md         goldmark.Markdown
	Pages      map[string]*DocPage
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
		Pages: make(map[string]*DocPage),
	}
}

// Load loads all documentation files.
func (l *DocsLoader) Load() error {
	l.Pages = make(map[string]*DocPage)

	rootFiles := []string{"README.md", "CONTRIBUTING.md", "CHANGELOG.md", "SECURITY.md"}
	for _, f := range rootFiles {
		path := filepath.Join(l.rootDir, f)
		if _, err := os.Stat(path); err == nil {
			if err := l.loadFile(path, "General"); err != nil {
				log.Printf("Warning: failed to load %s: %v", f, err)
			}
		}
	}

	err := filepath.WalkDir(l.docsDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !strings.HasSuffix(path, ".md") {
			return nil
		}
		return l.loadFile(path, l.categorize(path))
	})
	if err != nil && !os.IsNotExist(err) {
		return err
	}

	l.buildNavigation()
	return nil
}

func (l *DocsLoader) loadFile(path, category string) error {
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

	l.Pages[slug] = &DocPage{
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

func (l *DocsLoader) categorize(path string) string {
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

	for slug, page := range l.Pages {
		categoryMap[page.Category] = append(categoryMap[page.Category], NavItem{
			Title: page.Title,
			Slug:  slug,
			Path:  page.Path,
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

	for slug, page := range l.Pages {
		if strings.Contains(strings.ToLower(page.Title), query) ||
			strings.Contains(strings.ToLower(string(page.Content)), query) {
			results = append(results, map[string]string{
				"title": page.Title,
				"slug":  slug,
			})
		}
	}

	return results
}

// DocsTemplate is the HTML template for documentation pages.
var DocsTemplate = template.Must(template.New("page").Parse(`<!DOCTYPE html>
<html lang="en">
<head>
    <meta charset="UTF-8">
    <meta name="viewport" content="width=device-width, initial-scale=1.0">
    <title>{{.Title}} - Go Scalping</title>
    <link rel="preconnect" href="https://fonts.googleapis.com">
    <link rel="preconnect" href="https://fonts.gstatic.com" crossorigin>
    <link href="https://fonts.googleapis.com/css2?family=Inter:wght@400;500;600&family=JetBrains+Mono:wght@400;500&display=swap" rel="stylesheet">
    <link rel="stylesheet" href="/static/style.css">
    <link rel="stylesheet" href="https://cdnjs.cloudflare.com/ajax/libs/highlight.js/11.9.0/styles/github-dark.min.css">
</head>
<body>
    <header class="header">
        <button class="menu-toggle" onclick="toggleSidebar()">☰</button>
        <a href="/" class="header-logo">
            <span>⚡</span> Go Scalping
        </a>
        <nav class="header-nav">
            <a href="/account">Account</a>
            <a href="/liquidation">Liquidation</a>
            <a href="/trades">Trades</a>
        </nav>
        <div class="header-right">
            <div class="header-status">
                <span class="status-dot"></span>
                <span>Online</span>
            </div>
        </div>
    </header>

    <div class="app-container">
        <nav class="sidebar" id="sidebar">
            <div class="sidebar-header">
                <div class="search-box">
                    <input type="text" id="search" placeholder="Search docs... (⌘K)" autocomplete="off">
                    <div class="search-results" id="search-results"></div>
                </div>
            </div>
            {{range .Navigation}}
            <div class="nav-category">
                <div class="nav-category-title">{{.Name}}</div>
                {{range .Items}}
                <a href="/doc/{{.Slug}}" class="nav-item{{if eq .Slug $.CurrentDoc}} active{{end}}">{{.Title}}</a>
                {{end}}
            </div>
            {{end}}
        </nav>

        <main class="main">
            <article class="content">
                {{.Content}}
            </article>
        </main>
    </div>

    <script src="https://cdnjs.cloudflare.com/ajax/libs/highlight.js/11.9.0/highlight.min.js"></script>
    <script src="https://cdnjs.cloudflare.com/ajax/libs/highlight.js/11.9.0/languages/go.min.js"></script>
    <script src="https://cdnjs.cloudflare.com/ajax/libs/highlight.js/11.9.0/languages/yaml.min.js"></script>
    <script src="https://cdnjs.cloudflare.com/ajax/libs/highlight.js/11.9.0/languages/bash.min.js"></script>
    <script src="https://cdnjs.cloudflare.com/ajax/libs/highlight.js/11.9.0/languages/json.min.js"></script>
    <script src="https://cdnjs.cloudflare.com/ajax/libs/highlight.js/11.9.0/languages/python.min.js"></script>
    <script src="/static/app.js"></script>
</body>
</html>
`))
