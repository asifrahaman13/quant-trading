package main

import (
	"embed"
	"fmt"
	"net/http"
	"strings"
)

// Server is the documentation HTTP server.
type Server struct {
	loader      *DocsLoader
	staticFiles embed.FS
}

// NewServer creates a new documentation server.
func NewServer(loader *DocsLoader, staticFiles embed.FS) *Server {
	return &Server{
		loader:      loader,
		staticFiles: staticFiles,
	}
}

// HandleIndex redirects to the first documentation page.
func (s *Server) HandleIndex(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}

	if _, ok := s.loader.Docs["readme"]; ok {
		http.Redirect(w, r, "/doc/readme", http.StatusFound)
		return
	}
	if len(s.loader.Navigation) > 0 && len(s.loader.Navigation[0].Items) > 0 {
		http.Redirect(w, r, "/doc/"+s.loader.Navigation[0].Items[0].Slug, http.StatusFound)
		return
	}
	http.Error(w, "No documentation found", http.StatusNotFound)
}

// HandleDoc serves a documentation page.
func (s *Server) HandleDoc(w http.ResponseWriter, r *http.Request) {
	slug := strings.TrimPrefix(r.URL.Path, "/doc/")
	slug = strings.TrimSuffix(slug, "/")

	doc, ok := s.loader.Docs[slug]
	if !ok {
		http.NotFound(w, r)
		return
	}

	data := PageData{
		Title:      doc.Title,
		Content:    doc.Content,
		Navigation: s.loader.Navigation,
		CurrentDoc: slug,
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := PageTemplate.Execute(w, data); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

// HandleStatic serves static files (CSS, JS, HTML).
func (s *Server) HandleStatic(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimPrefix(r.URL.Path, "/")
	content, err := s.staticFiles.ReadFile(path)
	if err != nil {
		http.NotFound(w, r)
		return
	}

	switch {
	case strings.HasSuffix(path, ".css"):
		w.Header().Set("Content-Type", "text/css")
	case strings.HasSuffix(path, ".js"):
		w.Header().Set("Content-Type", "application/javascript")
	case strings.HasSuffix(path, ".html"):
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
	}
	w.Write(content)
}

// HandleAccount serves the account page.
func (s *Server) HandleAccount(w http.ResponseWriter, r *http.Request) {
	content, err := s.staticFiles.ReadFile("static/account.html")
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Write(content)
}

// HandleChart serves the chart page.
func (s *Server) HandleChart(w http.ResponseWriter, r *http.Request) {
	content, err := s.staticFiles.ReadFile("static/chart.html")
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Write(content)
}

// HandleTrades serves the trades page.
func (s *Server) HandleTrades(w http.ResponseWriter, r *http.Request) {
	content, err := s.staticFiles.ReadFile("static/trades.html")
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Write(content)
}

// HandleLiquidation serves the liquidation page.
func (s *Server) HandleLiquidation(w http.ResponseWriter, r *http.Request) {
	content, err := s.staticFiles.ReadFile("static/liquidation.html")
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Write(content)
}

// HandleSearch handles search API requests.
func (s *Server) HandleSearch(w http.ResponseWriter, r *http.Request) {
	query := strings.ToLower(r.URL.Query().Get("q"))
	if query == "" {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte("[]"))
		return
	}

	results := s.loader.Search(query)

	w.Header().Set("Content-Type", "application/json")
	fmt.Fprintf(w, "[")
	for i, r := range results {
		if i > 0 {
			fmt.Fprintf(w, ",")
		}
		fmt.Fprintf(w, `{"title":"%s","slug":"%s"}`, r["title"], r["slug"])
	}
	fmt.Fprintf(w, "]")
}
