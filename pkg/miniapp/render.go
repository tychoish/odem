package miniapp

import (
	"bytes"
	"cmp"
	"fmt"
	"html/template"
	"io/fs"
	"net/http"
	"path"
	"slices"
	"strings"
)

// Renderer renders full HTML pages (wrapped in the Telegram shell layout for
// standard requests, or bare "content" fragments for HTMX requests) and named
// partial templates.
type Renderer interface {
	RenderPage(w http.ResponseWriter, r *http.Request, name string, data any) error
	RenderPartial(w http.ResponseWriter, name string, data any) error
}

// RenderOptions configures TemplateRenderer.
type RenderOptions struct {
	Title       string
	BasePath    string
	HTMXCDNURL  string
	LocalAssets bool
	DevMode     bool
	FuncMap     template.FuncMap
	LayoutFS    fs.FS
}

type layoutData struct {
	Title    string
	BasePath string
	HTMXURL  string
	User     *TelegramUser
	Data     any
	Content  template.HTML
}

// TemplateRenderer prepares layout and app templates at initialization, so
// request handling performs no filesystem reads or template parsing.
type TemplateRenderer struct {
	title       string
	basePath    string
	htmxURL     string
	pages       map[string]*template.Template
	partials    *template.Template
	pageNames   map[string]string
	sharedPages *template.Template
}

// IsHTMX reports whether r was triggered by HTMX (HX-Request: true).
func IsHTMX(r *http.Request) bool {
	return strings.EqualFold(r.Header.Get("HX-Request"), "true")
}

// HTMXScriptURL resolves the HTMX script URL based on local/dev flags and the
// configured CDN URL.
func HTMXScriptURL(cdnURL string, localAssets, devMode bool) string {
	if localAssets || devMode {
		return LocalHTMXPath
	}
	return cmp.Or(cdnURL, DefaultHTMXCDNURL)
}

// NewTemplateRenderer parses the layout and app templates at initialization.
// Custom layouts and conflicting definitions have isolated template sets.
func NewTemplateRenderer(appTemplates fs.FS, opts RenderOptions) (*TemplateRenderer, error) {
	lfs := opts.LayoutFS
	if lfs == nil {
		lfs = layoutFS
	}

	layoutBytes, err := fs.ReadFile(lfs, "templates/layout.html")
	if err != nil {
		return nil, fmt.Errorf("miniapp: read layout template: %w", err)
	}

	funcs := template.FuncMap{}
	for k, v := range opts.FuncMap {
		funcs[k] = v
	}

	type tmplFile struct {
		relPath string
		base    string
		content string
	}

	var files []tmplFile
	if appTemplates != nil {
		err = fs.WalkDir(appTemplates, ".", func(p string, d fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if d.IsDir() || path.Ext(p) != ".html" {
				return nil
			}
			b, err := fs.ReadFile(appTemplates, p)
			if err != nil {
				return fmt.Errorf("miniapp: read template %s: %w", p, err)
			}
			files = append(files, tmplFile{
				relPath: p,
				base:    path.Base(p),
				content: string(b),
			})
			return nil
		})
		if err != nil {
			return nil, fmt.Errorf("miniapp: walk app templates: %w", err)
		}
		slices.SortFunc(files, func(a, b tmplFile) int {
			return strings.Compare(a.relPath, b.relPath)
		})
	}

	// Page-local definitions may override same-named definitions in other files.
	// Preserve that behavior with isolated template sets when names collide.
	fastLayout := opts.LayoutFS == nil
	definitions := make(map[string]bool)
	if fastLayout {
		for _, f := range files {
			parsed, err := template.New("page").Funcs(funcs).Parse(f.content)
			if err != nil {
				return nil, fmt.Errorf("miniapp: parse template %s: %w", f.relPath, err)
			}
			for _, t := range parsed.Templates() {
				if t.Name() == "page" || t.Name() == "content" {
					continue
				}
				if definitions[t.Name()] {
					fastLayout = false
				}
				definitions[t.Name()] = true
			}
		}
	}
	if opts.LayoutFS == nil && !fastLayout {
		layoutBytes = []byte(strings.ReplaceAll(string(layoutBytes), "{{.Content}}", `{{template "content" .Data}}`))
	}

	shared := template.New("miniapp").Funcs(funcs)
	if _, err := shared.Parse(string(layoutBytes)); err != nil {
		return nil, fmt.Errorf("miniapp: parse layout template: %w", err)
	}
	for _, f := range files {
		if _, err := shared.Parse(f.content); err != nil {
			return nil, fmt.Errorf("miniapp: parse template %s: %w", f.relPath, err)
		}
	}

	// The embedded layout accepts rendered content, allowing all pages to share
	// one template set. Custom layouts retain their existing template semantics.
	if fastLayout {
		pageNames := make(map[string]string, len(files)*2)
		var lastContent string
		for i, f := range files {
			parsed, err := template.New("page").Funcs(funcs).Parse(f.content)
			if err != nil {
				return nil, fmt.Errorf("miniapp: parse template %s: %w", f.relPath, err)
			}
			if content := parsed.Lookup("content"); content != nil && content.Tree != nil {
				lastContent = fmt.Sprintf("miniapp-page-%d", i)
				if _, err := shared.AddParseTree(lastContent, content.Tree); err != nil {
					return nil, err
				}
			}
			if content := parsed.Lookup("content"); content != nil && content.Tree != nil {
				pageNames[f.base], pageNames[f.relPath] = lastContent, lastContent
			}
		}
		for _, f := range files {
			if _, ok := pageNames[f.relPath]; !ok {
				pageNames[f.relPath] = lastContent
			}
			pageNames[f.base] = pageNames[f.relPath]
		}
		return &TemplateRenderer{title: opts.Title, basePath: opts.BasePath,
			htmxURL:   HTMXScriptURL(opts.HTMXCDNURL, opts.LocalAssets, opts.DevMode),
			pageNames: pageNames, sharedPages: shared, partials: shared}, nil
	}

	pages := make(map[string]*template.Template, len(files)*2)
	for _, f := range files {
		cloned, err := shared.Clone()
		if err != nil {
			return nil, fmt.Errorf("miniapp: clone templates for %s: %w", f.relPath, err)
		}
		if _, err := cloned.Parse(f.content); err != nil {
			return nil, fmt.Errorf("miniapp: bind page template %s: %w", f.relPath, err)
		}
		pages[f.base] = cloned
		pages[f.relPath] = cloned
	}

	return &TemplateRenderer{
		title:    opts.Title,
		basePath: opts.BasePath,
		htmxURL:  HTMXScriptURL(opts.HTMXCDNURL, opts.LocalAssets, opts.DevMode),
		pages:    pages,
		partials: shared,
	}, nil
}

// RenderPage renders page name. When IsHTMX(r) is true it writes only the
// "content" block; otherwise it wraps "content" in the full "layout" shell.
func (tr *TemplateRenderer) RenderPage(w http.ResponseWriter, r *http.Request, name string, data any) error {
	if tr.sharedPages != nil {
		page, ok := tr.pageNames[name]
		if !ok {
			return fmt.Errorf("miniapp: unknown page template %q", name)
		}
		var content bytes.Buffer
		if err := tr.sharedPages.ExecuteTemplate(&content, page, data); err != nil {
			return fmt.Errorf("miniapp: render page %q: %w", name, err)
		}
		if IsHTMX(r) {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, err := w.Write(content.Bytes())
			return err
		}
		var user *TelegramUser
		if u, ok := UserFromContext(r.Context()); ok {
			user = u
		}
		ld := layoutData{Title: tr.title, BasePath: tr.basePath, HTMXURL: tr.htmxURL,
			User: user, Data: data, Content: template.HTML(content.String())}
		var buf bytes.Buffer
		if err := tr.sharedPages.ExecuteTemplate(&buf, "layout", ld); err != nil {
			return fmt.Errorf("miniapp: render page %q: %w", name, err)
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, err := w.Write(buf.Bytes())
		return err
	}
	tmpl, ok := tr.pages[name]
	if !ok {
		return fmt.Errorf("miniapp: unknown page template %q", name)
	}

	var buf bytes.Buffer
	if IsHTMX(r) {
		if err := tmpl.ExecuteTemplate(&buf, "content", data); err != nil {
			return fmt.Errorf("miniapp: render htmx page %q: %w", name, err)
		}
	} else {
		var user *TelegramUser
		if u, ok := UserFromContext(r.Context()); ok {
			user = u
		}
		ld := layoutData{
			Title:    tr.title,
			BasePath: tr.basePath,
			HTMXURL:  tr.htmxURL,
			User:     user,
			Data:     data,
		}
		if err := tmpl.ExecuteTemplate(&buf, "layout", ld); err != nil {
			return fmt.Errorf("miniapp: render page %q: %w", name, err)
		}
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, err := buf.WriteTo(w)
	return err
}

// RenderPartial renders a named template block without the page layout shell.
func (tr *TemplateRenderer) RenderPartial(w http.ResponseWriter, name string, data any) error {
	var buf bytes.Buffer
	if err := tr.partials.ExecuteTemplate(&buf, name, data); err != nil {
		return fmt.Errorf("miniapp: render partial %q: %w", name, err)
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, err := buf.WriteTo(w)
	return err
}
