package main

import "html/template"

// DocPage represents a single documentation page.
type DocPage struct {
	Title    string
	Slug     string
	Category string
	Content  template.HTML
	Path     string
}

// NavItem represents a navigation item in the sidebar.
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

// PageData is the data passed to the page template.
type PageData struct {
	Title      string
	Content    template.HTML
	Navigation []NavCategory
	CurrentDoc string
}
