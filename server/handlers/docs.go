package handlers

import (
	"encoding/json"
	"html/template"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/gorilla/mux"
	"github.com/rs/zerolog"
)

// DocsHandler handles documentation endpoints
type DocsHandler struct {
	logger   zerolog.Logger
	rootPath string
}

// DocInfo represents metadata about a documentation file
type DocInfo struct {
	Name  string `json:"name"`
	Path  string `json:"path"`
	Title string `json:"title"`
}

// NewDocsHandler creates a new documentation handler
func NewDocsHandler(rootPath string, logger zerolog.Logger) *DocsHandler {
	return &DocsHandler{
		logger:   logger.With().Str("handler", "docs").Logger(),
		rootPath: rootPath,
	}
}

// ListDocs returns a list of available documentation files
func (h *DocsHandler) ListDocs(w http.ResponseWriter, r *http.Request) {
	docs := []DocInfo{}

	// Add docs from docs/ directory
	docsDir := filepath.Join(h.rootPath, "docs")
	entries, err := os.ReadDir(docsDir)
	if err == nil {
		for _, entry := range entries {
			if !entry.IsDir() && strings.HasSuffix(entry.Name(), ".md") {
				name := strings.TrimSuffix(entry.Name(), ".md")
				docs = append(docs, DocInfo{
					Name:  name,
					Path:  "/api/docs/" + name,
					Title: formatTitle(name),
				})
			}
		}
	}

	// Add root documentation files
	rootDocs := []struct {
		file  string
		name  string
		title string
	}{
		{"README.md", "readme", "README"},
		{"CONTRIBUTING.md", "contributing", "Contributing Guide"},
	}

	for _, doc := range rootDocs {
		if _, err := os.Stat(filepath.Join(h.rootPath, doc.file)); err == nil {
			docs = append(docs, DocInfo{
				Name:  doc.name,
				Path:  "/api/docs/" + doc.name,
				Title: doc.title,
			})
		}
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(docs)
}

// GetDoc returns a specific documentation file
func (h *DocsHandler) GetDoc(w http.ResponseWriter, r *http.Request) {
	vars := mux.Vars(r)
	docName := vars["name"]

	// Determine the file path
	var filePath string
	var title string

	switch strings.ToLower(docName) {
	case "readme":
		filePath = filepath.Join(h.rootPath, "README.md")
		title = "README"
	case "contributing":
		filePath = filepath.Join(h.rootPath, "CONTRIBUTING.md")
		title = "Contributing Guide"
	default:
		// Look in docs directory
		filePath = filepath.Join(h.rootPath, "docs", docName+".md")
		title = formatTitle(docName)
	}

	// Read the file
	content, err := os.ReadFile(filePath)
	if err != nil {
		h.logger.Warn().Str("doc", docName).Str("path", filePath).Err(err).Msg("Documentation not found")
		http.Error(w, "Documentation not found", http.StatusNotFound)
		return
	}

	// Check if client wants raw markdown or HTML
	accept := r.Header.Get("Accept")
	if strings.Contains(accept, "text/markdown") || r.URL.Query().Get("format") == "raw" {
		w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
		w.Write(content)
		return
	}

	// Render as HTML
	h.renderHTML(w, title, string(content))
}

// DocsIndex serves the documentation index page
func (h *DocsHandler) DocsIndex(w http.ResponseWriter, r *http.Request) {
	// Redirect to docs list or serve an index page
	docs := []DocInfo{}

	// Add docs from docs/ directory
	docsDir := filepath.Join(h.rootPath, "docs")
	entries, err := os.ReadDir(docsDir)
	if err == nil {
		for _, entry := range entries {
			if !entry.IsDir() && strings.HasSuffix(entry.Name(), ".md") {
				name := strings.TrimSuffix(entry.Name(), ".md")
				docs = append(docs, DocInfo{
					Name:  name,
					Path:  "/api/docs/" + name,
					Title: formatTitle(name),
				})
			}
		}
	}

	// Add root documentation files
	rootDocs := []struct {
		file  string
		name  string
		title string
	}{
		{"README.md", "readme", "README"},
		{"CONTRIBUTING.md", "contributing", "Contributing Guide"},
	}

	for _, doc := range rootDocs {
		if _, err := os.Stat(filepath.Join(h.rootPath, doc.file)); err == nil {
			docs = append(docs, DocInfo{
				Name:  doc.name,
				Path:  "/api/docs/" + doc.name,
				Title: doc.title,
			})
		}
	}

	h.renderIndexHTML(w, docs)
}

// renderHTML renders markdown content as HTML page
func (h *DocsHandler) renderHTML(w http.ResponseWriter, title, markdown string) {
	tmpl, err := template.New("docs").Parse(docsPageTemplate)
	if err != nil {
		h.logger.Error().Err(err).Msg("Failed to parse template")
		http.Error(w, "Internal server error", http.StatusInternalServerError)
		return
	}

	// Escape the markdown for safe JavaScript embedding
	escapedMarkdown, _ := json.Marshal(markdown)

	data := struct {
		Title   string
		Content template.JS
	}{
		Title:   title,
		Content: template.JS(escapedMarkdown),
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := tmpl.Execute(w, data); err != nil {
		h.logger.Error().Err(err).Msg("Failed to render template")
	}
}

// renderIndexHTML renders the documentation index page
func (h *DocsHandler) renderIndexHTML(w http.ResponseWriter, docs []DocInfo) {
	tmpl, err := template.New("index").Parse(docsIndexTemplate)
	if err != nil {
		h.logger.Error().Err(err).Msg("Failed to parse template")
		http.Error(w, "Internal server error", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := tmpl.Execute(w, docs); err != nil {
		h.logger.Error().Err(err).Msg("Failed to render template")
	}
}

// formatTitle converts a filename to a readable title
func formatTitle(name string) string {
	// Replace hyphens and underscores with spaces
	title := strings.ReplaceAll(name, "-", " ")
	title = strings.ReplaceAll(title, "_", " ")

	// Capitalize first letter of each word
	words := strings.Fields(title)
	for i, word := range words {
		if len(word) > 0 {
			words[i] = strings.ToUpper(string(word[0])) + strings.ToLower(word[1:])
		}
	}

	return strings.Join(words, " ")
}

// HTML Templates
const docsPageTemplate = `<!DOCTYPE html>
<html lang="en">
<head>
    <meta charset="UTF-8">
    <meta name="viewport" content="width=device-width, initial-scale=1.0">
    <title>{{.Title}} - SMC Trading System</title>
    <script src="https://cdn.jsdelivr.net/npm/marked/marked.min.js"></script>
    <style>
        :root {
            --bg-primary: #0d1117;
            --bg-secondary: #161b22;
            --bg-tertiary: #21262d;
            --text-primary: #c9d1d9;
            --text-secondary: #8b949e;
            --text-link: #58a6ff;
            --border-color: #30363d;
            --code-bg: #161b22;
        }

        * { box-sizing: border-box; margin: 0; padding: 0; }

        body {
            font-family: -apple-system, BlinkMacSystemFont, 'Segoe UI', Helvetica, Arial, sans-serif;
            background-color: var(--bg-primary);
            color: var(--text-primary);
            line-height: 1.6;
        }

        .container { max-width: 1012px; margin: 0 auto; padding: 32px 24px; }

        .header {
            display: flex;
            align-items: center;
            justify-content: space-between;
            padding-bottom: 16px;
            border-bottom: 1px solid var(--border-color);
            margin-bottom: 32px;
        }

        .header h1 { font-size: 24px; font-weight: 600; }

        .nav-links { display: flex; gap: 16px; flex-wrap: wrap; }
        .nav-links a { color: var(--text-link); text-decoration: none; font-size: 14px; }
        .nav-links a:hover { text-decoration: underline; }

        .content {
            background-color: var(--bg-secondary);
            border: 1px solid var(--border-color);
            border-radius: 6px;
            padding: 32px;
        }

        .content h1 { font-size: 2em; border-bottom: 1px solid var(--border-color); padding-bottom: 0.3em; margin-bottom: 16px; margin-top: 24px; }
        .content h1:first-child { margin-top: 0; }
        .content h2 { font-size: 1.5em; border-bottom: 1px solid var(--border-color); padding-bottom: 0.3em; margin-top: 24px; margin-bottom: 16px; }
        .content h3 { font-size: 1.25em; margin-top: 24px; margin-bottom: 16px; }
        .content p { margin-bottom: 16px; }
        .content a { color: var(--text-link); text-decoration: none; }
        .content a:hover { text-decoration: underline; }
        .content code { background-color: var(--bg-tertiary); padding: 0.2em 0.4em; border-radius: 6px; font-family: ui-monospace, SFMono-Regular, Menlo, Consolas, monospace; font-size: 85%; }
        .content pre { background-color: var(--code-bg); border: 1px solid var(--border-color); border-radius: 6px; padding: 16px; overflow-x: auto; margin-bottom: 16px; }
        .content pre code { background-color: transparent; padding: 0; }
        .content ul, .content ol { padding-left: 2em; margin-bottom: 16px; }
        .content li { margin-bottom: 4px; }
        .content blockquote { border-left: 4px solid var(--border-color); padding-left: 16px; color: var(--text-secondary); margin-bottom: 16px; }
        .content table { border-collapse: collapse; width: 100%; margin-bottom: 16px; }
        .content th, .content td { border: 1px solid var(--border-color); padding: 8px 16px; text-align: left; }
        .content th { background-color: var(--bg-tertiary); font-weight: 600; }
        .content hr { border: none; border-top: 1px solid var(--border-color); margin: 24px 0; }

        .footer { margin-top: 32px; padding-top: 16px; border-top: 1px solid var(--border-color); text-align: center; color: var(--text-secondary); font-size: 14px; }

        @media (max-width: 768px) {
            .container { padding: 16px; }
            .content { padding: 16px; }
            .header { flex-direction: column; gap: 16px; align-items: flex-start; }
        }
    </style>
</head>
<body>
    <div class="container">
        <div class="header">
            <h1>{{.Title}}</h1>
            <div class="nav-links">
                <a href="/api/docs">All Docs</a>
                <a href="/api/docs/readme">README</a>
                <a href="/api/docs/contributing">Contributing</a>
                <a href="/api/docs/multi-exchange">Multi-Exchange</a>
                <a href="/api/health">Health</a>
            </div>
        </div>
        <div class="content" id="content">Loading...</div>
        <div class="footer">SMC Trading System Documentation</div>
    </div>
    <script>
        const markdown = {{.Content}};
        document.getElementById('content').innerHTML = marked.parse(markdown);
    </script>
</body>
</html>`

const docsIndexTemplate = `<!DOCTYPE html>
<html lang="en">
<head>
    <meta charset="UTF-8">
    <meta name="viewport" content="width=device-width, initial-scale=1.0">
    <title>Documentation - SMC Trading System</title>
    <style>
        :root {
            --bg-primary: #0d1117;
            --bg-secondary: #161b22;
            --bg-tertiary: #21262d;
            --text-primary: #c9d1d9;
            --text-secondary: #8b949e;
            --text-link: #58a6ff;
            --border-color: #30363d;
        }

        * { box-sizing: border-box; margin: 0; padding: 0; }

        body {
            font-family: -apple-system, BlinkMacSystemFont, 'Segoe UI', Helvetica, Arial, sans-serif;
            background-color: var(--bg-primary);
            color: var(--text-primary);
            line-height: 1.6;
        }

        .container { max-width: 800px; margin: 0 auto; padding: 32px 24px; }

        .header {
            text-align: center;
            padding-bottom: 32px;
            border-bottom: 1px solid var(--border-color);
            margin-bottom: 32px;
        }

        .header h1 { font-size: 2.5em; margin-bottom: 8px; }
        .header p { color: var(--text-secondary); }

        .docs-grid {
            display: grid;
            grid-template-columns: repeat(auto-fill, minmax(280px, 1fr));
            gap: 16px;
        }

        .doc-card {
            background-color: var(--bg-secondary);
            border: 1px solid var(--border-color);
            border-radius: 6px;
            padding: 20px;
            text-decoration: none;
            color: var(--text-primary);
            transition: border-color 0.2s, transform 0.2s;
        }

        .doc-card:hover {
            border-color: var(--text-link);
            transform: translateY(-2px);
        }

        .doc-card h3 { margin-bottom: 8px; color: var(--text-link); }
        .doc-card p { color: var(--text-secondary); font-size: 14px; }

        .footer { margin-top: 48px; text-align: center; color: var(--text-secondary); font-size: 14px; }
        .footer a { color: var(--text-link); text-decoration: none; }
    </style>
</head>
<body>
    <div class="container">
        <div class="header">
            <h1>Documentation</h1>
            <p>SMC Trading System - Pure Smart Money Concept Implementation</p>
        </div>
        <div class="docs-grid">
            {{range .}}
            <a href="{{.Path}}" class="doc-card">
                <h3>{{.Title}}</h3>
                <p>{{.Name}}.md</p>
            </a>
            {{end}}
        </div>
        <div class="footer">
            <a href="/api/health">API Health</a> · Server running on port 4000
        </div>
    </div>
</body>
</html>`
