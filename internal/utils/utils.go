package utils

import (
	"crypto/md5"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"math/rand"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

func init() {
	rand.Seed(time.Now().UnixNano())
}

type Unit string

const (
	UnitMM Unit = "mm"
	UnitPT Unit = "pt"
	UnitPX Unit = "px"
)

const (
	mmPerInch = 25.4
	ptPerInch = 72.0
	pxPerInch = 96.0
)

func ConvertUnit(value float64, from, to Unit) float64 {
	if from == to {
		return value
	}
	mm := value
	switch from {
	case UnitPT:
		mm = value * mmPerInch / ptPerInch
	case UnitPX:
		mm = value * mmPerInch / pxPerInch
	}
	switch to {
	case UnitPT:
		return mm * ptPerInch / mmPerInch
	case UnitPX:
		return mm * pxPerInch / mmPerInch
	}
	return mm
}

func ToPT(value float64, unit Unit) float64 { return ConvertUnit(value, unit, UnitPT) }
func ToMM(value float64, unit Unit) float64 { return ConvertUnit(value, unit, UnitMM) }

func RandomString(n int) string {
	const letters = "abcdefghijklmnopqrstuvwxyz0123456789"
	b := make([]byte, n)
	for i := range b {
		b[i] = letters[rand.Intn(len(letters))]
	}
	return string(b)
}

func RandomID() string {
	return fmt.Sprintf("%s%d%s", RandomString(4), time.Now().UnixNano()%1000000, RandomString(4))
}

func MD5Hash(data []byte) string {
	h := md5.Sum(data)
	return hex.EncodeToString(h[:])
}

func SHA256Hash(data []byte) string {
	h := sha256.Sum256(data)
	return hex.EncodeToString(h[:])
}

func FileMD5(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := md5.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func EnsureDir(path string) error {
	return os.MkdirAll(path, 0755)
}

func FileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func TempFile(prefix, suffix string) (*os.File, string, error) {
	dir := os.TempDir()
	name := prefix + RandomString(12) + suffix
	path := filepath.Join(dir, name)
	f, err := os.Create(path)
	if err != nil {
		return nil, "", err
	}
	return f, path, nil
}

func FormatNumber(n interface{}, decimals int) string {
	var f float64
	switch v := n.(type) {
	case int:
		f = float64(v)
	case int64:
		f = float64(v)
	case float64:
		f = v
	case string:
		pf, err := strconv.ParseFloat(v, 64)
		if err != nil {
			return v
		}
		f = pf
	default:
		return fmt.Sprintf("%v", n)
	}
	return strconv.FormatFloat(f, 'f', decimals, 64)
}

func FormatDate(t time.Time, layout string) string {
	if layout == "" {
		layout = "2006-01-02 15:04:05"
	}
	return t.Format(layout)
}

func ParseDate(s, layout string) (time.Time, error) {
	if layout == "" {
		layout = "2006-01-02 15:04:05"
	}
	return time.Parse(layout, s)
}

var stripRe = regexp.MustCompile(`<[^>]*>`)

func StripHTML(html string) string {
	return strings.TrimSpace(stripRe.ReplaceAllString(html, ""))
}

func ExtractCJKChars(s string) string {
	var cjk []rune
	seen := make(map[rune]bool)
	for _, r := range s {
		isCJK := (r >= 0x4E00 && r <= 0x9FFF) ||
			(r >= 0x3400 && r <= 0x4DBF) ||
			(r >= 0x3040 && r <= 0x30FF) ||
			(r >= 0xAC00 && r <= 0xD7AF) ||
			(r >= 0xFF00 && r <= 0xFFEF)
		if isCJK && !seen[r] {
			seen[r] = true
			cjk = append(cjk, r)
		}
	}
	return string(cjk)
}

func CountCJKChars(s string) int {
	return utf8.RuneCountInString(ExtractCJKChars(s))
}

func SanitizeFilename(name string) string {
	re := regexp.MustCompile(`[<>:"/\\|?*\x00-\x1f]`)
	name = re.ReplaceAllString(name, "_")
	name = strings.TrimSpace(name)
	if len(name) > 200 {
		name = name[:200]
	}
	return name
}

func RetryWithBackoff(attempts int, fn func() error) error {
	var err error
	for i := 0; i < attempts; i++ {
		err = fn()
		if err == nil {
			return nil
		}
		if i < attempts-1 {
			backoff := time.Duration(1<<uint(i)) * time.Second
			if backoff > 30*time.Second {
				backoff = 30 * time.Second
			}
			time.Sleep(backoff)
		}
	}
	return err
}

type Set map[string]struct{}

func NewSet(items ...string) Set {
	s := make(Set)
	for _, it := range items {
		s[it] = struct{}{}
	}
	return s
}

func (s Set) Has(item string) bool { _, ok := s[item]; return ok }
func (s Set) Add(item string)     { s[item] = struct{}{} }

func Clamp(v, min, max int) int {
	if v < min {
		return min
	}
	if v > max {
		return max
	}
	return v
}

func ClampF(v, min, max float64) float64 {
	if v < min {
		return min
	}
	if v > max {
		return max
	}
	return v
}
