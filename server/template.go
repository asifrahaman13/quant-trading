package main

import "html/template"

var PageTemplate = template.Must(template.New("page").Parse(`<!DOCTYPE html>
<html lang="en">
<head>
    <meta charset="UTF-8">
    <meta name="viewport" content="width=device-width, initial-scale=1.0">
    <title>{{.Title}} - Go Scalping Docs</title>
    <link rel="stylesheet" href="/static/style.css">
    <link rel="stylesheet" href="https://cdnjs.cloudflare.com/ajax/libs/highlight.js/11.9.0/styles/github-dark.min.css">
</head>
<body>
    <button class="menu-toggle" onclick="toggleSidebar()">☰</button>
    
    <nav class="sidebar" id="sidebar">
        <div class="sidebar-header">
            <h1>Go Scalping</h1>
            <div class="search-box">
                <input type="text" id="search" placeholder="Search docs... (Ctrl+K)" autocomplete="off">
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
