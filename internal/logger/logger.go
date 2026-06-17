package logger

import (
	"encoding/json"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"time"

	"github.com/pdfmaster/pdfcore/internal/config"
	"github.com/pdfmaster/pdfcore/internal/utils"
)

type Level int

const (
	LevelDebug Level = iota
	LevelInfo
	LevelWarn
	LevelError
	LevelFatal
)

func (l Level) String() string {
	switch l {
	case LevelDebug:
		return "DEBUG"
	case LevelInfo:
		return "INFO"
	case LevelWarn:
		return "WARN"
	case LevelError:
		return "ERROR"
	default:
		return "FATAL"
	}
}

type Logger struct {
	out   io.Writer
	level Level
	mu    sync.Mutex
}

var std = New(os.Stdout, LevelInfo)

func New(out io.Writer, level Level) *Logger {
	return &Logger{out: out, level: level}
}

func SetLevel(l Level) { std.level = l }

func (l *Logger) log(level Level, msg string, fields map[string]interface{}) {
	if level < l.level {
		return
	}
	_, file, line, _ := runtime.Caller(3)
	entry := map[string]interface{}{
		"ts":      time.Now().Format(time.RFC3339Nano),
		"level":   level.String(),
		"msg":     msg,
		"src":     fmt.Sprintf("%s:%d", filepath.Base(file), line),
	}
	for k, v := range fields {
		entry[k] = v
	}
	b, err := json.Marshal(entry)
	if err != nil {
		b = []byte(fmt.Sprintf("%s: %s", level, msg))
	}
	l.mu.Lock()
	fmt.Fprintln(l.out, string(b))
	l.mu.Unlock()
}

func Debug(msg string, fields ...map[string]interface{}) {
	std.log(LevelDebug, msg, mergeFields(fields))
}
func Info(msg string, fields ...map[string]interface{})  { std.log(LevelInfo, msg, mergeFields(fields)) }
func Warn(msg string, fields ...map[string]interface{})  { std.log(LevelWarn, msg, mergeFields(fields)) }
func Error(msg string, fields ...map[string]interface{}) { std.log(LevelError, msg, mergeFields(fields)) }
func Fatal(msg string, fields ...map[string]interface{}) {
	std.log(LevelFatal, msg, mergeFields(fields))
	os.Exit(1)
}

func mergeFields(f []map[string]interface{}) map[string]interface{} {
	if len(f) == 0 {
		return nil
	}
	out := make(map[string]interface{})
	for _, m := range f {
		for k, v := range m {
			out[k] = v
		}
	}
	return out
}

type AuditEntry struct {
	ID          string                 `json:"id"`
	Timestamp   time.Time              `json:"ts"`
	UserID      string                 `json:"user_id"`
	UserIP      string                 `json:"user_ip"`
	Action      string                 `json:"action"`
	TemplateID  string                 `json:"template_id,omitempty"`
	DataHash    string                 `json:"data_hash"`
	Success     bool                   `json:"success"`
	DurationMs  int64                  `json:"duration_ms"`
	OutputSize  int64                  `json:"output_size,omitempty"`
	ErrorMsg    string                 `json:"error_msg,omitempty"`
	Extra       map[string]interface{} `json:"extra,omitempty"`
}

type Auditor struct {
	cfg    config.AuditConfig
	file   *os.File
	logger *log.Logger
	mu     sync.Mutex
}

var auditor *Auditor

func InitAuditor(cfg config.AuditConfig) error {
	if !cfg.Enabled {
		return nil
	}
	if err := utils.EnsureDir(cfg.LogDir); err != nil {
		return err
	}
	path := filepath.Join(cfg.LogDir, "audit.log")
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
	if err != nil {
		return err
	}
	auditor = &Auditor{cfg: cfg, file: f, logger: log.New(f, "", 0)}
	go auditor.rotateRoutine()
	return nil
}

func (a *Auditor) rotateRoutine() {
	t := time.NewTicker(time.Hour)
	defer t.Stop()
	for range t.C {
		a.mu.Lock()
		fi, err := a.file.Stat()
		a.mu.Unlock()
		if err == nil && fi.Size() >= a.cfg.MaxFileSize*1024*1024 {
			a.rotate()
		}
	}
}

func (a *Auditor) rotate() {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.file != nil {
		a.file.Close()
	}
	path := filepath.Join(a.cfg.LogDir, "audit.log")
	ts := time.Now().Format("20060102150405")
	_ = os.Rename(path, path+"."+ts)
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
	if err == nil {
		a.file = f
		a.logger = log.New(f, "", 0)
	}
	a.pruneOld()
}

func (a *Auditor) pruneOld() {
	entries, _ := os.ReadDir(a.cfg.LogDir)
	count := 0
	var oldFiles []os.DirEntry
	for _, e := range entries {
		if e.Name() != "audit.log" && filepath.Ext(e.Name()) != "" {
			oldFiles = append(oldFiles, e)
			count++
		}
	}
	if count > a.cfg.MaxBackups {
		for i := 0; i < count-a.cfg.MaxBackups; i++ {
			_ = os.Remove(filepath.Join(a.cfg.LogDir, oldFiles[i].Name()))
		}
	}
}

func RecordAudit(e AuditEntry) {
	if auditor == nil {
		return
	}
	if e.ID == "" {
		e.ID = utils.RandomID()
	}
	if e.Timestamp.IsZero() {
		e.Timestamp = time.Now()
	}
	b, err := json.Marshal(e)
	if err != nil {
		return
	}
	auditor.mu.Lock()
	auditor.logger.Println(string(b))
	auditor.mu.Unlock()
}
