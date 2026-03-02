package main

import "html/template"

var PageTemplate = template.Must(template.New("page").Parse(`<!DOCTYPE html>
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
            <a href="/chart">Charts</a>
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
