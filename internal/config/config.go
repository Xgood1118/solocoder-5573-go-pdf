package config

import (
	"os"
	"strconv"
	"time"
)

type Config struct {
	Server   ServerConfig
	HTML2PDF HTML2PDFConfig
	RateLim  RateLimitConfig
	Queue    QueueConfig
	Fonts    FontsConfig
	Storage  StorageConfig
	Audit    AuditConfig
}

type ServerConfig struct {
	Port         int
	ReadTimeout  time.Duration
	WriteTimeout time.Duration
	Mode         string
}

type HTML2PDFConfig struct {
	DefaultBackend string
	Chrome         ChromeConfig
	Wkhtmltopdf    WkhtmltopdfConfig
}

type ChromeConfig struct {
	Path       string
	NoSandbox  bool
	Timeout    time.Duration
	PoolSize   int
	UserAgent  string
	WindowSize [2]int
}

type WkhtmltopdfConfig struct {
	Path    string
	Timeout time.Duration
	DPI     int
}

type RateLimitConfig struct {
	PerIP      int
	PerUser    int
	Window     time.Duration
	Enabled    bool
}

type QueueConfig struct {
	WorkerCount int
	MaxSize     int
	RetryCount  int
}

type FontsConfig struct {
	Dir              string
	DefaultFont      string
	DefaultCJKFont   string
	EnableSubset     bool
	SubsetThreshold  int
}

type StorageConfig struct {
	OutputDir   string
	TemplateDir string
	MaxFileSize int64
}

type AuditConfig struct {
	Enabled     bool
	LogDir      string
	MaxFileSize int64
	MaxBackups  int
}

func Load() *Config {
	return &Config{
		Server: ServerConfig{
			Port:         getEnvInt("PORT", 8080),
			ReadTimeout:  getEnvDuration("READ_TIMEOUT", 30*time.Second),
			WriteTimeout: getEnvDuration("WRITE_TIMEOUT", 60*time.Second),
			Mode:         getEnvStr("GIN_MODE", "release"),
		},
		HTML2PDF: HTML2PDFConfig{
			DefaultBackend: getEnvStr("HTML2PDF_BACKEND", "chrome"),
			Chrome: ChromeConfig{
				Path:       getEnvStr("CHROME_PATH", ""),
				NoSandbox:  getEnvBool("CHROME_NO_SANDBOX", true),
				Timeout:    getEnvDuration("CHROME_TIMEOUT", 60*time.Second),
				PoolSize:   getEnvInt("CHROME_POOL", 5),
				UserAgent:  getEnvStr("CHROME_UA", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36"),
				WindowSize: [2]int{1920, 1080},
			},
			Wkhtmltopdf: WkhtmltopdfConfig{
				Path:    getEnvStr("WKHTMLTOPDF_PATH", "wkhtmltopdf"),
				Timeout: getEnvDuration("WKHTMLTOPDF_TIMEOUT", 120*time.Second),
				DPI:     getEnvInt("WKHTMLTOPDF_DPI", 96),
			},
		},
		RateLim: RateLimitConfig{
			PerIP:   getEnvInt("RATE_LIMIT_IP", 60),
			PerUser: getEnvInt("RATE_LIMIT_USER", 300),
			Window:  getEnvDuration("RATE_LIMIT_WINDOW", time.Minute),
			Enabled: getEnvBool("RATE_LIMIT_ENABLED", true),
		},
		Queue: QueueConfig{
			WorkerCount: getEnvInt("QUEUE_WORKERS", 4),
			MaxSize:     getEnvInt("QUEUE_MAX", 10000),
			RetryCount:  getEnvInt("QUEUE_RETRY", 3),
		},
		Fonts: FontsConfig{
			Dir:             getEnvStr("FONTS_DIR", "./assets/fonts"),
			DefaultFont:     getEnvStr("DEFAULT_FONT", "Helvetica"),
			DefaultCJKFont:  getEnvStr("DEFAULT_CJK_FONT", "NotoSansSC"),
			EnableSubset:    getEnvBool("FONT_SUBSET", true),
			SubsetThreshold: getEnvInt("FONT_SUBSET_THRESHOLD", 1000),
		},
		Storage: StorageConfig{
			OutputDir:   getEnvStr("OUTPUT_DIR", "./data/output"),
			TemplateDir: getEnvStr("TEMPLATE_DIR", "./data/templates"),
			MaxFileSize: int64(getEnvInt("MAX_FILE_SIZE", 100)) * 1024 * 1024,
		},
		Audit: AuditConfig{
			Enabled:     getEnvBool("AUDIT_ENABLED", true),
			LogDir:      getEnvStr("AUDIT_DIR", "./data/audit"),
			MaxFileSize: int64(getEnvInt("AUDIT_MAX_SIZE", 100)),
			MaxBackups:  getEnvInt("AUDIT_BACKUPS", 30),
		},
	}
}

func getEnvStr(key, def string) string {
	if v, ok := os.LookupEnv(key); ok && v != "" {
		return v
	}
	return def
}

func getEnvInt(key string, def int) int {
	if v, ok := os.LookupEnv(key); ok {
		if iv, err := strconv.Atoi(v); err == nil {
			return iv
		}
	}
	return def
}

func getEnvBool(key string, def bool) bool {
	if v, ok := os.LookupEnv(key); ok {
		if bv, err := strconv.ParseBool(v); err == nil {
			return bv
		}
	}
	return def
}

func getEnvDuration(key string, def time.Duration) time.Duration {
	if v, ok := os.LookupEnv(key); ok {
		if d, err := time.ParseDuration(v); err == nil {
			return d
		}
	}
	return def
}
