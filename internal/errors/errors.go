package errors

import (
	"fmt"
	"net/http"
)

type ErrorCode int

const (
	ErrBadRequest          ErrorCode = 40000
	ErrInvalidParams       ErrorCode = 40001
	ErrTemplateNotFound    ErrorCode = 40002
	ErrTemplateCompile     ErrorCode = 40003
	ErrSchemaValidation    ErrorCode = 40004
	ErrInvalidHTML         ErrorCode = 40005
	ErrInvalidPDF          ErrorCode = 40006
	ErrUnsupportedFormat   ErrorCode = 40007
	ErrBatchInProgress     ErrorCode = 40008
	ErrRateLimitExceeded   ErrorCode = 42900
	ErrUnauthorized        ErrorCode = 40100
	ErrForbidden           ErrorCode = 40300
	ErrNotFound            ErrorCode = 40400
	ErrInternal            ErrorCode = 50000
	ErrPDFGeneration       ErrorCode = 50001
	ErrHTML2PDF            ErrorCode = 50002
	ErrPDFProcess          ErrorCode = 50003
	ErrFontLoading         ErrorCode = 50004
	ErrOCR                 ErrorCode = 50005
	ErrSigning             ErrorCode = 50006
	ErrQueueFull           ErrorCode = 50300
	ErrBackendUnavailable  ErrorCode = 50301
	ErrEncryption          ErrorCode = 50007
	ErrDecryption          ErrorCode = 50008
)

type AppError struct {
	Code    ErrorCode `json:"code"`
	Message string    `json:"message"`
	Detail  string    `json:"detail,omitempty"`
	Err     error     `json:"-"`
}

func (e *AppError) Error() string {
	if e.Err != nil {
		return fmt.Sprintf("[%d] %s: %v", e.Code, e.Message, e.Err)
	}
	return fmt.Sprintf("[%d] %s", e.Code, e.Message)
}

func (e *AppError) Unwrap() error { return e.Err }

func (e *AppError) HTTPStatus() int {
	switch {
	case e.Code >= 40000 && e.Code < 40100:
		return http.StatusBadRequest
	case e.Code >= 40100 && e.Code < 40300:
		return http.StatusUnauthorized
	case e.Code >= 40300 && e.Code < 40400:
		return http.StatusForbidden
	case e.Code >= 40400 && e.Code < 40500:
		return http.StatusNotFound
	case e.Code >= 42900 && e.Code < 43000:
		return http.StatusTooManyRequests
	case e.Code >= 50300 && e.Code < 50400:
		return http.StatusServiceUnavailable
	default:
		return http.StatusInternalServerError
	}
}

func New(code ErrorCode, msg string) *AppError {
	return &AppError{Code: code, Message: msg}
}

func Wrap(code ErrorCode, msg string, err error) *AppError {
	return &AppError{Code: code, Message: msg, Err: err, Detail: err.Error()}
}

func BadRequest(msg string) *AppError                   { return New(ErrBadRequest, msg) }
func InvalidParams(msg string) *AppError                { return New(ErrInvalidParams, msg) }
func InvalidParamsDetail(msg, detail string) *AppError  { return &AppError{Code: ErrInvalidParams, Message: msg, Detail: detail} }
func TemplateNotFound(id string) *AppError              { return New(ErrTemplateNotFound, "template not found: "+id) }
func TemplateCompile(msg string, err error) *AppError   { return Wrap(ErrTemplateCompile, msg, err) }
func SchemaValidation(msg string) *AppError             { return New(ErrSchemaValidation, msg) }
func RateLimitExceeded(msg string) *AppError            { return New(ErrRateLimitExceeded, msg) }
func Unauthorized(msg string) *AppError                 { return New(ErrUnauthorized, msg) }
func Forbidden(msg string) *AppError                    { return New(ErrForbidden, msg) }
func NotFound(msg string) *AppError                     { return New(ErrNotFound, msg) }
func Internal(msg string, err error) *AppError          { return Wrap(ErrInternal, msg, err) }
func PDFGeneration(msg string, err error) *AppError     { return Wrap(ErrPDFGeneration, msg, err) }
func HTML2PDF(msg string, err error) *AppError          { return Wrap(ErrHTML2PDF, msg, err) }
func PDFProcess(msg string, err error) *AppError        { return Wrap(ErrPDFProcess, msg, err) }
func FontLoading(msg string, err error) *AppError       { return Wrap(ErrFontLoading, msg, err) }
func OCR(msg string, err error) *AppError               { return Wrap(ErrOCR, msg, err) }
func Signing(msg string, err error) *AppError           { return Wrap(ErrSigning, msg, err) }
func QueueFull(msg string) *AppError                    { return New(ErrQueueFull, msg) }
func BackendUnavailable(msg string) *AppError           { return New(ErrBackendUnavailable, msg) }
func Encryption(msg string, err error) *AppError        { return Wrap(ErrEncryption, msg, err) }
func Decryption(msg string, err error) *AppError        { return Wrap(ErrDecryption, msg, err) }
