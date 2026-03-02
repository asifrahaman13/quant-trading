package main

import (
	"embed"
	"flag"
	"fmt"
	"log"
	"net/http"
)

//go:embed static/*
var staticFiles embed.FS

func main() {
	port := flag.Int("port", 3000, "Port to serve on")
	docsDir := flag.String("docs", "docs", "Documentation directory")
	rootDir := flag.String("root", ".", "Root directory for README, etc.")
	flag.Parse()

	// Load documentation
	loader := NewDocsLoader(*docsDir, *rootDir)
	if err := loader.Load(); err != nil {
		log.Fatalf("Failed to load docs: %v", err)
	}

	// Create server
	srv := NewServer(loader, staticFiles)

	// Register routes
	http.HandleFunc("/", srv.HandleIndex)
	http.HandleFunc("/doc/", srv.HandleDoc)
	http.HandleFunc("/static/", srv.HandleStatic)
	http.HandleFunc("/api/search", srv.HandleSearch)

	addr := fmt.Sprintf(":%d", *port)
	log.Printf("📚 Documentation server running at http://localhost%s", addr)
	log.Fatal(http.ListenAndServe(addr, nil))
}
