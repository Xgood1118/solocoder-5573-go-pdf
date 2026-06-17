package template

import (
	"fmt"
	"io/ioutil"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/aymerick/raymond"
	apperr "github.com/pdfmaster/pdfcore/internal/errors"
	"github.com/pdfmaster/pdfcore/internal/utils"
)

type LayoutInfo struct {
	ID          string
	Name        string
	Category    string
	Description string
	Content     string
	Layout      string
	Partials    map[string]string
	Schema      *TemplateSchema
	EngineType  string
}

type Engine struct {
	mu       sync.RWMutex
	layouts  map[string]*raymond.Template
	layoutSrc map[string]string
	partials map[string]*raymond.Template
	schemas  map[string]*TemplateSchema
	helpers  map[string]interface{}
	infoMap  map[string]*LayoutInfo
	tplDir   string
}

func NewEngine(tplDir string) *Engine {
	e := &Engine{
		layouts:   make(map[string]*raymond.Template),
		layoutSrc: make(map[string]string),
		partials:  make(map[string]*raymond.Template),
		schemas:   make(map[string]*TemplateSchema),
		helpers:   make(map[string]interface{}),
		infoMap:   make(map[string]*LayoutInfo),
		tplDir:    tplDir,
	}
	RegisterBuiltinHelpers()
	return e
}

func (e *Engine) RegisterHelper(name string, fn interface{}) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.helpers[name] = fn
	raymond.RegisterHelper(name, fn)
}

func (e *Engine) RegisterHelpers(helpers map[string]interface{}) {
	e.mu.Lock()
	defer e.mu.Unlock()
	for n, f := range helpers {
		e.helpers[n] = f
		raymond.RegisterHelper(n, f)
	}
}

func (e *Engine) RegisterPartial(name, content string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	tpl, err := raymond.Parse(content)
	if err != nil {
		return apperr.TemplateCompile("partial: "+name, err)
	}
	raymond.RegisterPartialTemplate(name, tpl)
	e.partials[name] = tpl
	return nil
}

func (e *Engine) RegisterLayout(id, content, layout string, partials map[string]string, schema *TemplateSchema) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	for pname, pcontent := range partials {
		ptpl, err := raymond.Parse(pcontent)
		if err != nil {
			return apperr.TemplateCompile("partial: "+pname, err)
		}
		raymond.RegisterPartialTemplate(pname, ptpl)
		e.partials[pname] = ptpl
	}
	finalContent := content
	if layout != "" {
		if parentSrc, ok := e.layoutSrc[layout]; ok {
			finalContent = strings.Replace(parentSrc, "{{{yield}}}", content, 1)
			finalContent = strings.Replace(finalContent, "{{yield}}", content, 1)
		}
	}
	tpl, err := raymond.Parse(finalContent)
	if err != nil {
		return apperr.TemplateCompile("template: "+id, err)
	}
	e.layouts[id] = tpl
	e.layoutSrc[id] = finalContent
	if schema != nil {
		e.schemas[id] = schema
	}
	e.infoMap[id] = &LayoutInfo{
		ID:       id,
		Content:  content,
		Layout:   layout,
		Partials: partials,
		Schema:   schema,
	}
	return nil
}

func (e *Engine) RegisterFromFile(id, path string) error {
	b, err := ioutil.ReadFile(path)
	if err != nil {
		return apperr.Wrap(apperr.ErrTemplateNotFound, "read file", err)
	}
	dir := filepath.Dir(path)
	base := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	if id == "" {
		id = base
	}
	info, perr := parseTemplateMeta(string(b))
	if perr != nil {
		return perr
	}
	partials := make(map[string]string)
	_ = filepath.Walk(dir, func(p string, fi os.FileInfo, err error) error {
		if err != nil || fi.IsDir() {
			return err
		}
		if strings.HasPrefix(filepath.Base(p), "_") &&
			(strings.HasSuffix(p, ".hbs") || strings.HasSuffix(p, ".handlebars")) {
			name := strings.TrimPrefix(strings.TrimSuffix(filepath.Base(p), filepath.Ext(p)), "_")
			pb, rerr := ioutil.ReadFile(p)
			if rerr == nil {
				partials[name] = string(pb)
			}
		}
		return nil
	})
	var schema *TemplateSchema
	sp := filepath.Join(dir, base+".schema.json")
	if utils.FileExists(sp) {
		sb, rerr := ioutil.ReadFile(sp)
		if rerr == nil {
			s, perr2 := ParseSchema(sb)
			if perr2 == nil {
				schema = s
			}
		}
	}
	return e.RegisterLayout(id, info.Content, info.Layout, partials, schema)
}

type tplMeta struct {
	Content string
	Layout  string
}

func parseTemplateMeta(src string) (*tplMeta, error) {
	m := &tplMeta{}
	lines := strings.Split(src, "\n")
	contentStart := 0
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "{{!--") && strings.Contains(trimmed, "layout:") {
			idx := strings.Index(trimmed, "layout:")
			rest := trimmed[idx+7:]
			rest = strings.Trim(rest, " --}}")
			rest = strings.Trim(rest, "\"'")
			m.Layout = strings.TrimSpace(rest)
			continue
		}
		if strings.HasPrefix(trimmed, "{{!--") && strings.Contains(trimmed, "--}}") && !strings.Contains(trimmed, "layout:") {
			contentStart = i + 1
			break
		}
	}
	if contentStart > 0 {
		m.Content = strings.Join(lines[contentStart:], "\n")
	} else {
		m.Content = src
	}
	return m, nil
}

func (e *Engine) Has(id string) bool {
	e.mu.RLock()
	defer e.mu.RUnlock()
	_, ok := e.layouts[id]
	return ok
}

func (e *Engine) GetSchema(id string) *TemplateSchema {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.schemas[id]
}

func (e *Engine) List() []*LayoutInfo {
	e.mu.RLock()
	defer e.mu.RUnlock()
	out := make([]*LayoutInfo, 0, len(e.infoMap))
	for _, v := range e.infoMap {
		out = append(out, v)
	}
	return out
}

func (e *Engine) Render(id string, data map[string]interface{}) (string, []ValidationError, error) {
	e.mu.RLock()
	tpl, ok := e.layouts[id]
	schema := e.schemas[id]
	e.mu.RUnlock()
	if !ok {
		return "", nil, apperr.TemplateNotFound(id)
	}
	verrs := make([]ValidationError, 0)
	if schema != nil {
		verrs, data = schema.Validate(data)
		if len(verrs) > 0 {
			msgs := make([]string, len(verrs))
			for i, ve := range verrs {
				msgs[i] = fmt.Sprintf("%s: %s", ve.Field, ve.Message)
			}
			return "", verrs, apperr.SchemaValidation(strings.Join(msgs, "; "))
		}
	}
	result, err := tpl.Exec(data)
	if err != nil {
		return "", verrs, apperr.TemplateCompile("render: "+id, err)
	}
	return result, verrs, nil
}

func (e *Engine) RenderString(tplStr string, data map[string]interface{}) (string, error) {
	tpl, err := raymond.Parse(tplStr)
	if err != nil {
		return "", apperr.TemplateCompile("inline template", err)
	}
	result, err := tpl.Exec(data)
	if err != nil {
		return "", apperr.TemplateCompile("render inline", err)
	}
	return result, nil
}

func (e *Engine) LoadDir(dir string) error {
	return filepath.Walk(dir, func(path string, fi os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if fi.IsDir() {
			return nil
		}
		ext := filepath.Ext(path)
		if ext != ".hbs" && ext != ".handlebars" {
			return nil
		}
		rel, _ := filepath.Rel(dir, path)
		rel = filepath.ToSlash(rel)
		id := strings.TrimSuffix(rel, ext)
		id = strings.TrimSuffix(id, filepath.Ext(id))
		return e.RegisterFromFile(id, path)
	})
}
