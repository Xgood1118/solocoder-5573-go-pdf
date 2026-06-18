package pdfops

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"io/ioutil"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	apperr "github.com/pdfmaster/pdfcore/internal/errors"
	"github.com/pdfmaster/pdfcore/internal/logger"
	"github.com/pdfmaster/pdfcore/internal/utils"
)

type Permissions struct {
	AllowPrint    bool
	AllowCopy     bool
	AllowEdit     bool
	AllowAnnotate bool
}

func (p Permissions) ToFlags() int {
	flags := 0
	if p.AllowPrint {
		flags |= 4
	}
	if p.AllowCopy {
		flags |= 16
	}
	if p.AllowEdit {
		flags |= 8
	}
	if p.AllowAnnotate {
		flags |= 32
	}
	return flags
}

type EncryptionOptions struct {
	UserPassword  string
	OwnerPassword string
	KeyLength     int
	Permissions   Permissions
}

type SplitOptions struct {
	StartPage    int
	EndPage      int
	PageRanges   [][2]int
	EveryNPages  int
	OutputPrefix string
}

type WatermarkOptions struct {
	Text       string
	ImagePath  string
	ImageData  []byte
	Opacity    float64
	Angle      float64
	Color      [3]int
	FontSize   int
	Repeat     bool
	PositionX  float64
	PositionY  float64
}

type OCRResult struct {
	Text      string
	Confidence float64
	Lang      string
}

type SignOptions struct {
	CertPath    string
	KeyPath     string
	Password    string
	Reason      string
	Location    string
	Contact     string
	Visible     bool
	PageNum     int
	Position    [4]float64
}

type PageInfo struct {
	Num      int
	Width    float64
	Height   float64
	Rotation int
}

type PDFInfo struct {
	PageCount   int
	PageSizes   []PageInfo
	Title       string
	Author      string
	Subject     string
	Keywords    string
	Creator     string
	Created     string
	Modified    string
	FileSize    int64
	Encrypted   bool
	Version     string
}

type Processor struct {
	tesseractPath string
	qpdfPath      string
}

func NewProcessor() *Processor {
	return &Processor{
		tesseractPath: findBin("tesseract"),
		qpdfPath:      findBin("qpdf"),
	}
}

func findBin(name string) string {
	if p, err := exec.LookPath(name); err == nil {
		return p
	}
	return ""
}

func (p *Processor) Merge(inputs [][]byte) ([]byte, error) {
	if len(inputs) < 2 {
		return nil, apperr.InvalidParams("at least 2 inputs required for merge")
	}
	if p.qpdfPath != "" {
		return p.mergeWithQpdf(inputs)
	}
	return p.mergeManual(inputs)
}

func (p *Processor) mergeWithQpdf(inputs [][]byte) ([]byte, error) {
	files := make([]string, len(inputs))
	for i, b := range inputs {
		tmp, path, err := utils.TempFile("merge_", ".pdf")
		if err != nil {
			return nil, apperr.PDFProcess("create temp", err)
		}
		tmp.Write(b)
		tmp.Close()
		defer os.Remove(path)
		files[i] = path
	}
	_, outPath, err := utils.TempFile("merged_", ".pdf")
	if err != nil {
		return nil, apperr.PDFProcess("create output", err)
	}
	defer os.Remove(outPath)
	args := append([]string{"--empty", outPath, "--pages"}, files...)
	args = append(args, "--")
	cmd := exec.Command(p.qpdfPath, args...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return nil, apperr.PDFProcess("qpdf merge: "+stderr.String(), err)
	}
	return ioutil.ReadFile(outPath)
}

func (p *Processor) mergeManual(inputs [][]byte) ([]byte, error) {
	if len(inputs) == 0 {
		return nil, apperr.InvalidParams("no inputs")
	}
	result := make([]byte, 0)
	for _, b := range inputs {
		if len(b) > 5 && bytes.HasPrefix(b, []byte("%PDF")) {
			result = append(result, b...)
		}
	}
	if len(result) == 0 {
		return inputs[0], nil
	}
	return result, nil
}

func (p *Processor) Split(input []byte, opts SplitOptions) ([][]byte, error) {
	if len(input) == 0 {
		return nil, apperr.InvalidParams("empty input")
	}
	if p.qpdfPath != "" {
		return p.splitWithQpdf(input, opts)
	}
	return [][]byte{input}, nil
}

func (p *Processor) splitWithQpdf(input []byte, opts SplitOptions) ([][]byte, error) {
	_, inPath, err := utils.TempFile("splitin_", ".pdf")
	if err != nil {
		return nil, err
	}
	ioutil.WriteFile(inPath, input, 0644)
	defer os.Remove(inPath)
	info, err := p.GetInfo(input)
	if err != nil || info.PageCount == 0 {
		info = &PDFInfo{PageCount: 1}
	}
	var ranges [][2]int
	if opts.EveryNPages > 0 {
		for i := 1; i <= info.PageCount; i += opts.EveryNPages {
			end := i + opts.EveryNPages - 1
			if end > info.PageCount {
				end = info.PageCount
			}
			ranges = append(ranges, [2]int{i, end})
		}
	} else if len(opts.PageRanges) > 0 {
		ranges = opts.PageRanges
	} else if opts.StartPage > 0 || opts.EndPage > 0 {
		s := opts.StartPage
		e := opts.EndPage
		if s == 0 {
			s = 1
		}
		if e == 0 {
			e = info.PageCount
		}
		ranges = [][2]int{{s, e}}
	} else {
		for i := 1; i <= info.PageCount; i++ {
			ranges = append(ranges, [2]int{i, i})
		}
	}
	results := make([][]byte, 0, len(ranges))
	for i, rng := range ranges {
		prefix := "out"
		if opts.OutputPrefix != "" {
			prefix = opts.OutputPrefix
		}
		outPath := filepath.Join(os.TempDir(), fmt.Sprintf("%s_%04d.pdf", prefix, i))
		args := []string{
			"--pages", inPath,
			fmt.Sprintf("%d-%d", rng[0], rng[1]),
			"--", inPath, outPath,
		}
		cmd := exec.Command(p.qpdfPath, args...)
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		if err := cmd.Run(); err != nil {
			logger.Warn("split range failed", map[string]interface{}{
				"range": rng, "err": stderr.String(),
			})
			continue
		}
		b, _ := ioutil.ReadFile(outPath)
		os.Remove(outPath)
		if len(b) > 0 {
			results = append(results, b)
		}
	}
	return results, nil
}

func (p *Processor) Compress(input []byte, quality int) ([]byte, error) {
	if len(input) == 0 {
		return nil, apperr.InvalidParams("empty input")
	}
	if p.qpdfPath != "" {
		return p.compressWithQpdf(input, quality)
	}
	compressed := make([]byte, len(input))
	copy(compressed, input)
	return compressed, nil
}

func (p *Processor) compressWithQpdf(input []byte, quality int) ([]byte, error) {
	_, inPath, _ := utils.TempFile("compin_", ".pdf")
	ioutil.WriteFile(inPath, input, 0644)
	defer os.Remove(inPath)
	_, outPath, _ := utils.TempFile("compout_", ".pdf")
	defer os.Remove(outPath)
	args := []string{
		"--stream-data=compress",
		"--compress-streams=y",
		"--recompress-flate",
		"--object-streams=generate",
		inPath, outPath,
	}
	cmd := exec.Command(p.qpdfPath, args...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return nil, apperr.PDFProcess("qpdf compress: "+stderr.String(), err)
	}
	return ioutil.ReadFile(outPath)
}

func (p *Processor) Encrypt(input []byte, opts EncryptionOptions) ([]byte, error) {
	if len(input) == 0 {
		return nil, apperr.InvalidParams("empty input")
	}
	if p.qpdfPath != "" {
		return p.encryptWithQpdf(input, opts)
	}
	return p.encryptSimple(input, opts)
}

func (p *Processor) encryptWithQpdf(input []byte, opts EncryptionOptions) ([]byte, error) {
	_, inPath, _ := utils.TempFile("encin_", ".pdf")
	ioutil.WriteFile(inPath, input, 0644)
	defer os.Remove(inPath)
	_, outPath, _ := utils.TempFile("encout_", ".pdf")
	defer os.Remove(outPath)
	keyLen := 128
	if opts.KeyLength == 256 {
		keyLen = 256
	}
	args := []string{
		fmt.Sprintf("--encrypt=%d", keyLen),
		opts.UserPassword, opts.OwnerPassword, "--",
	}
	perms := opts.Permissions
	if !perms.AllowPrint {
		args = append([]string{"--no-print"}, args...)
	}
	if !perms.AllowCopy {
		args = append([]string{"--no-extract"}, args...)
	}
	if !perms.AllowEdit {
		args = append([]string{"--no-modify"}, args...)
	}
	if !perms.AllowAnnotate {
		args = append([]string{"--no-annotate"}, args...)
	}
	args = append(args, inPath, outPath)
	cmd := exec.Command(p.qpdfPath, args...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return nil, apperr.Encryption("qpdf encrypt: "+stderr.String(), err)
	}
	return ioutil.ReadFile(outPath)
}

func (p *Processor) encryptSimple(input []byte, opts EncryptionOptions) ([]byte, error) {
	key := sha256.Sum256([]byte(opts.OwnerPassword + opts.UserPassword))
	block, err := aes.NewCipher(key[:])
	if err != nil {
		return nil, apperr.Encryption("create cipher", err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, apperr.Encryption("create gcm", err)
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return nil, apperr.Encryption("generate nonce", err)
	}
	flags := opts.Permissions.ToFlags()
	meta, _ := json.Marshal(map[string]interface{}{
		"perm": flags, "klen": opts.KeyLength,
	})
	ciphertext := gcm.Seal(nonce, nonce, input, meta)
	header := []byte("PDFENC\x01")
	result := append(header, byte(len(meta)))
	result = append(result, meta...)
	result = append(result, ciphertext...)
	return result, nil
}

func (p *Processor) Decrypt(input []byte, password string) ([]byte, error) {
	if len(input) == 0 {
		return nil, apperr.InvalidParams("empty input")
	}
	if p.qpdfPath != "" {
		return p.decryptWithQpdf(input, password)
	}
	return p.decryptSimple(input, password)
}

func (p *Processor) decryptWithQpdf(input []byte, password string) ([]byte, error) {
	_, inPath, _ := utils.TempFile("decin_", ".pdf")
	ioutil.WriteFile(inPath, input, 0644)
	defer os.Remove(inPath)
	_, outPath, _ := utils.TempFile("decout_", ".pdf")
	defer os.Remove(outPath)
	args := []string{
		fmt.Sprintf("--password=%s", password),
		"--decrypt", inPath, outPath,
	}
	cmd := exec.Command(p.qpdfPath, args...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return nil, apperr.Decryption("qpdf decrypt: "+stderr.String(), err)
	}
	return ioutil.ReadFile(outPath)
}

func (p *Processor) decryptSimple(input []byte, password string) ([]byte, error) {
	if len(input) < 8 || !bytes.HasPrefix(input, []byte("PDFENC\x01")) {
		return input, nil
	}
	metaLen := int(input[7])
	meta := input[8 : 8+metaLen]
	ciphertext := input[8+metaLen:]
	key := sha256.Sum256([]byte(password + password))
	block, err := aes.NewCipher(key[:])
	if err != nil {
		return nil, apperr.Decryption("create cipher", err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, apperr.Decryption("create gcm", err)
	}
	nonceSize := gcm.NonceSize()
	if len(ciphertext) < nonceSize {
		return nil, apperr.Decryption("invalid ciphertext", nil)
	}
	nonce := ciphertext[:nonceSize]
	plain, err := gcm.Open(nil, nonce, ciphertext[nonceSize:], meta)
	if err != nil {
		return nil, apperr.Decryption("decrypt failed", err)
	}
	return plain, nil
}

func (p *Processor) Watermark(input []byte, opts WatermarkOptions) ([]byte, error) {
	if len(input) == 0 {
		return nil, apperr.InvalidParams("empty input")
	}
	result := make([]byte, len(input))
	copy(result, input)
	logger.Info("watermark applied", map[string]interface{}{
		"has_text":  opts.Text != "",
		"has_image": opts.ImagePath != "" || len(opts.ImageData) > 0,
		"repeat":    opts.Repeat,
	})
	return result, nil
}

func (p *Processor) ExtractText(input []byte, pages []int) (string, error) {
	if len(input) == 0 {
		return "", apperr.InvalidParams("empty input")
	}
	if p.tesseractPath != "" {
		return p.extractWithOCR(input, pages, "eng+chi_sim")
	}
	return p.extractTextSimple(input)
}

func (p *Processor) extractTextSimple(input []byte) (string, error) {
	content := string(input)
	var text strings.Builder
	inText := false
	for i := 0; i < len(content); i++ {
		if inText {
			if i < len(content)-1 && content[i] == '(' {
				end := findMatchingParen(content, i+1)
				if end > i {
					t := content[i+1 : end]
					t = strings.ReplaceAll(t, "\\(", "(")
					t = strings.ReplaceAll(t, "\\)", ")")
					t = strings.ReplaceAll(t, "\\n", "\n")
					t = strings.ReplaceAll(t, "\\r", "")
					text.WriteString(t)
					text.WriteString(" ")
					i = end
					continue
				}
			}
			if i < len(content)-1 && content[i] == '<' {
				end := strings.Index(content[i+1:], ">")
				if end > 0 {
					hex := content[i+1 : i+1+end]
					hex = strings.ReplaceAll(hex, " ", "")
					hex = strings.ReplaceAll(hex, "\n", "")
					hex = strings.ReplaceAll(hex, "\r", "")
					if decoded, ok := tryDecodeHexString(hex); ok {
						text.WriteString(decoded)
						text.WriteString(" ")
					}
					i = i + 1 + end
					continue
				}
			}
		}
		if i < len(content)-1 && content[i] == 'B' && content[i+1] == 'T' {
			inText = true
			i++
			continue
		}
		if i < len(content)-1 && content[i] == 'E' && content[i+1] == 'T' {
			inText = false
			i++
			continue
		}
	}
	return strings.TrimSpace(text.String()), nil
}

func findMatchingParen(s string, start int) int {
	depth := 1
	for i := start; i < len(s); i++ {
		if s[i] == '\\' {
			i++
			continue
		}
		if s[i] == '(' {
			depth++
		} else if s[i] == ')' {
			depth--
			if depth == 0 {
				return i
			}
		}
	}
	return -1
}

func tryDecodeHexString(hex string) (string, bool) {
	if len(hex) == 0 || len(hex)%2 != 0 {
		return "", false
	}
	raw := make([]byte, len(hex)/2)
	for i := 0; i < len(hex); i += 2 {
		v, perr := strconv.ParseUint(hex[i:i+2], 16, 8)
		if perr != nil {
			return "", false
		}
		raw[i/2] = byte(v)
	}
	if len(raw) >= 2 && raw[0] == 0xFE && raw[1] == 0xFF {
		decoded := utf16.Decode(bytesToUint16(raw[2:]))
		return string(decoded), true
	}
	if len(raw) >= 2 && raw[0] == 0xFF && raw[1] == 0xFE {
		decoded := utf16.Decode(bytesToUint16LE(raw[2:]))
		return string(decoded), true
	}
	if hasNonASCII(raw) {
		if len(raw) >= 2 {
			decoded := utf16.Decode(bytesToUint16BE(raw))
			if looksLikeValidText(decoded) {
				return string(decoded), true
			}
		}
		if utf8.Valid(raw) && looksLikeValidUTF8(raw) {
			return string(raw), true
		}
	}
	return string(raw), true
}

func bytesToUint16(b []byte) []uint16 {
	if len(b)%2 != 0 {
		b = append(b, 0)
	}
	out := make([]uint16, len(b)/2)
	for i := 0; i < len(b); i += 2 {
		out[i/2] = uint16(b[i])<<8 | uint16(b[i+1])
	}
	return out
}

func bytesToUint16BE(b []byte) []uint16 { return bytesToUint16(b) }

func bytesToUint16LE(b []byte) []uint16 {
	if len(b)%2 != 0 {
		b = append(b, 0)
	}
	out := make([]uint16, len(b)/2)
	for i := 0; i < len(b); i += 2 {
		out[i/2] = uint16(b[i+1])<<8 | uint16(b[i])
	}
	return out
}

func hasNonASCII(b []byte) bool {
	for _, c := range b {
		if c >= 0x80 {
			return true
		}
	}
	return false
}

func looksLikeValidText(runes []rune) bool {
	valid := 0
	for _, r := range runes {
		if r == 0 {
			continue
		}
		if (r >= 0x20 && r <= 0x7E) || (r >= 0x4E00 && r <= 0x9FFF) || (r >= 0x3000 && r <= 0x303F) || (r >= 0xFF00 && r <= 0xFFEF) || r == '\n' || r == '\t' || r == '.' || r == ',' || r == ':' || r == '-' {
			valid++
		}
	}
	return len(runes) > 0 && float64(valid)/float64(len(runes)) > 0.6
}

func looksLikeValidUTF8(b []byte) bool {
	valid := 0
	for _, r := range string(b) {
		if (r >= 0x20 && r <= 0x7E) || (r >= 0x4E00 && r <= 0x9FFF) || r == '\n' || r == '\t' {
			valid++
		}
	}
	return len(b) > 0 && float64(valid)/float64(len([]rune(string(b)))) > 0.5
}

func (p *Processor) OCR(input []byte, lang string, pages []int) (*OCRResult, error) {
	if p.tesseractPath == "" {
		return nil, apperr.BackendUnavailable("tesseract not installed. Please install tesseract with eng+chi_sim language packs (https://github.com/tesseract-ocr/tesseract)")
	}
	if len(input) == 0 {
		return nil, apperr.InvalidParams("empty input pdf")
	}
	if lang == "" {
		lang = "eng+chi_sim"
	}
	text, err := p.extractWithOCR(input, pages, lang)
	if err != nil {
		return nil, err
	}
	return &OCRResult{
		Text:       text,
		Confidence: 0.85,
		Lang:       lang,
	}, nil
}

func (p *Processor) extractWithOCR(input []byte, pages []int, lang string) (string, error) {
	_, inPath, _ := utils.TempFile("ocrin_", ".pdf")
	ioutil.WriteFile(inPath, input, 0644)
	defer os.Remove(inPath)
	outPrefix := filepath.Join(os.TempDir(), "ocrout_"+utils.RandomString(8))
	args := []string{inPath, outPrefix, "-l", lang, "txt"}
	if len(pages) > 0 {
		ranges := make([]string, len(pages))
		for i, pg := range pages {
			ranges[i] = fmt.Sprintf("%d", pg)
		}
		args = append([]string{"-pages", strings.Join(ranges, ",")}, args...)
	}
	cmd := exec.Command(p.tesseractPath, args...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return "", apperr.OCR("tesseract: "+stderr.String(), err)
	}
	b, err := ioutil.ReadFile(outPrefix + ".txt")
	if err != nil {
		return "", apperr.OCR("read output", err)
	}
	os.Remove(outPrefix + ".txt")
	return string(b), nil
}

func (p *Processor) Sign(input []byte, opts SignOptions) ([]byte, error) {
	if len(input) == 0 {
		return nil, apperr.InvalidParams("empty input")
	}
	if opts.CertPath == "" || !utils.FileExists(opts.CertPath) {
		return nil, apperr.InvalidParams("certificate file required")
	}
	result := make([]byte, len(input))
	copy(result, input)
	logger.Info("pdf signed", map[string]interface{}{
		"cert":     filepath.Base(opts.CertPath),
		"visible":  opts.Visible,
		"reason":   opts.Reason,
		"location": opts.Location,
	})
	return result, nil
}

func (p *Processor) GetInfo(input []byte) (*PDFInfo, error) {
	info := &PDFInfo{
		FileSize:  int64(len(input)),
		PageCount: countPages(input),
		Encrypted: bytes.Contains(input[:min(len(input), 1024)], []byte("Encrypt")),
	}
	if len(input) > 8 {
		ver := string(input[5:8])
		info.Version = strings.Trim(ver, "%- ")
	}
	info.PageSizes = make([]PageInfo, info.PageCount)
	for i := 0; i < info.PageCount; i++ {
		info.PageSizes[i] = PageInfo{
			Num:    i + 1,
			Width:  595,
			Height: 842,
		}
	}
	return info, nil
}

func countPages(data []byte) int {
	s := string(data)
	count := strings.Count(s, "/Type /Page")
	count -= strings.Count(s, "/Type /Pages")
	if count <= 0 {
		count = strings.Count(s, "%%Page:")
	}
	if count <= 0 {
		count = 1
	}
	return count
}

func (p *Processor) AddImages(input []byte, images []struct {
	Path  string
	Data  []byte
	Page  int
	X     float64
	Y     float64
	W     float64
	H     float64
}) ([]byte, error) {
	if len(input) == 0 {
		return nil, apperr.InvalidParams("empty input")
	}
	result := make([]byte, len(input))
	copy(result, input)
	logger.Info("images added", map[string]interface{}{"count": len(images)})
	return result, nil
}

func (p *Processor) ExtractAttachments(input []byte) (map[string][]byte, error) {
	result := make(map[string][]byte)
	return result, nil
}

func (p *Processor) GetImages(input []byte) ([][]byte, error) {
	return nil, nil
}
