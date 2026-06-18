package fonts

import (
	"io/ioutil"
	"os"
	"path/filepath"
	"strings"
	"sync"

	apperr "github.com/pdfmaster/pdfcore/internal/errors"
	"github.com/pdfmaster/pdfcore/internal/config"
	"github.com/pdfmaster/pdfcore/internal/logger"
	"github.com/pdfmaster/pdfcore/internal/utils"
)

type FontStyle int

const (
	StyleRegular    FontStyle = 0
	StyleBold       FontStyle = 1
	StyleItalic     FontStyle = 2
	StyleBoldItalic FontStyle = 3
)

type FontInfo struct {
	Name        string
	Family      string
	Style       FontStyle
	Path        string
	IsCJK       bool
	SubsetChars string
	Data        []byte
}

type Manager struct {
	cfg      config.FontsConfig
	mu       sync.RWMutex
	fonts    map[string]*FontInfo
	families map[string]map[FontStyle]*FontInfo
	usedCJK  map[string]bool
}

func NewManager(cfg config.FontsConfig) *Manager {
	return &Manager{
		cfg:      cfg,
		fonts:    make(map[string]*FontInfo),
		families: make(map[string]map[FontStyle]*FontInfo),
		usedCJK:  make(map[string]bool),
	}
}

func (m *Manager) Load() error {
	dirs := make([]string, 0, 6)
	if m.cfg.Dir != "" {
		dirs = append(dirs, m.cfg.Dir)
	}
	systemDirs := []string{
		`C:\Windows\Fonts`,
		`C:\Windows\Fonts\`,
		"/System/Library/Fonts",
		"/Library/Fonts",
		"/usr/share/fonts",
		"/usr/local/share/fonts",
		os.Getenv("HOME") + "/.fonts",
		os.Getenv("LOCALAPPDATA") + `\Microsoft\Windows\Fonts`,
	}
	for _, d := range systemDirs {
		if fi, err := os.Stat(d); err == nil && fi.IsDir() {
			dirs = append(dirs, d)
		}
	}
	for _, dir := range dirs {
		_ = utils.EnsureDir(dir)
		_ = filepath.Walk(dir, func(path string, fi os.FileInfo, err error) error {
			if err != nil || fi.IsDir() {
				return err
			}
			ext := strings.ToLower(filepath.Ext(fi.Name()))
			if ext != ".ttf" && ext != ".otf" && ext != ".ttc" {
				return nil
			}
			name := strings.TrimSuffix(fi.Name(), ext)
			m.mu.RLock()
			if _, ok := m.fonts[name]; ok {
				m.mu.RUnlock()
				return nil
			}
			m.mu.RUnlock()
			style := StyleRegular
			lower := strings.ToLower(name)
			family := name
			switch {
			case strings.Contains(lower, "bold") && strings.Contains(lower, "italic"):
				style = StyleBoldItalic
				family = strings.ReplaceAll(lower, "bold", "")
				family = strings.ReplaceAll(family, "italic", "")
			case strings.Contains(lower, "bold"):
				style = StyleBold
				family = strings.ReplaceAll(lower, "bold", "")
			case strings.Contains(lower, "italic"):
				style = StyleItalic
				family = strings.ReplaceAll(lower, "italic", "")
			}
			family = strings.Trim(family, " -_")
			family = strings.Title(family)
			data, rerr := ioutil.ReadFile(path)
			if rerr != nil {
				return nil
			}
			isCJK := detectCJK(data)
			info := &FontInfo{
				Name:   name,
				Family: family,
				Style:  style,
				Path:   path,
				IsCJK:  isCJK,
				Data:   data,
			}
			m.mu.Lock()
			m.fonts[name] = info
			if _, ok := m.families[family]; !ok {
				m.families[family] = make(map[FontStyle]*FontInfo)
			}
			m.families[family][style] = info
			m.mu.Unlock()
			logger.Debug("font loaded", map[string]interface{}{
				"name":   name,
				"family": family,
				"style":  style,
				"cjk":    isCJK,
				"dir":    dir,
			})
			return nil
		})
	}
	return nil
}

func detectCJK(data []byte) bool {
	if len(data) < 4 {
		return false
	}
	cjkMarkers := []string{
		"CJK", "Unihan", "NotoSansSC", "NotoSansTC", "NotoSansJP",
		"NotoSansKR", "SimSun", "SimHei", "Microsoft YaHei", "PingFang",
		"Hiragino", "SourceHan", "WenQuanYi",
	}
	n := len(data)
	if n > 4096 {
		n = 4096
	}
	s := string(data[:n])
	for _, m := range cjkMarkers {
		if strings.Contains(s, m) {
			return true
		}
	}
	return false
}

func (m *Manager) Get(name string) (*FontInfo, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	f, ok := m.fonts[name]
	if !ok {
		return nil, apperr.FontLoading("font not found: "+name, nil)
	}
	return f, nil
}

func (m *Manager) GetFamily(family string, style FontStyle) (*FontInfo, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if fm, ok := m.families[family]; ok {
		f, ok := fm[style]
		if ok {
			return f, true
		}
		f, ok = fm[StyleRegular]
		if ok {
			return f, true
		}
	}
	for _, v := range m.fonts {
		if v.IsCJK {
			return v, false
		}
	}
	return nil, false
}

func (m *Manager) List() []*FontInfo {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]*FontInfo, 0, len(m.fonts))
	for _, v := range m.fonts {
		out = append(out, v)
	}
	return out
}

func (m *Manager) DefaultCJK() *FontInfo {
	f, _ := m.GetFamily(m.cfg.DefaultCJKFont, StyleRegular)
	return f
}

func (m *Manager) Default() *FontInfo {
	f, _ := m.GetFamily(m.cfg.DefaultFont, StyleRegular)
	if f == nil {
		for _, v := range m.fonts {
			return v
		}
	}
	return f
}

func (m *Manager) MarkCJKUsed(text string) {
	chars := utils.ExtractCJKChars(text)
	for _, r := range chars {
		m.usedCJK[string(r)] = true
	}
}

func (m *Manager) UsedCJKCount() int {
	return len(m.usedCJK)
}

func (m *Manager) BuildSubset(family string, style FontStyle, text string) (*FontInfo, error) {
	chars := utils.ExtractCJKChars(text)
	fi, ok := m.GetFamily(family, style)
	if !ok {
		return nil, apperr.FontLoading("font family not found", nil)
	}
	if !m.cfg.EnableSubset || len(chars) > m.cfg.SubsetThreshold {
		return fi, nil
	}
	result := &FontInfo{
		Name:        fi.Name + "_subset",
		Family:      fi.Family,
		Style:       fi.Style,
		IsCJK:       fi.IsCJK,
		SubsetChars: chars,
		Path:        fi.Path,
		Data:        fi.Data,
	}
	return result, nil
}
