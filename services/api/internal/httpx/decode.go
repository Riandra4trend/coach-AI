package httpx

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"reflect"
	"strconv"
	"strings"

	"github.com/football-coach-ai/api/internal/apperr"
	"github.com/football-coach-ai/api/internal/messages"
)

const (
	CodeInvalidJSON    = "invalid_json"
	CodeInvalidField   = "invalid_field"
	CodeBodyTooLarge   = "body_too_large"
	unknownFieldPrefix = "json: unknown field "
	maxFieldLength     = 64
)

var typeWords = map[reflect.Kind]string{
	reflect.String: messages.TypeText, reflect.Bool: messages.TypeBoolean,
	reflect.Int: messages.TypeNumber, reflect.Int8: messages.TypeNumber, reflect.Int16: messages.TypeNumber,
	reflect.Int32: messages.TypeNumber, reflect.Int64: messages.TypeNumber, reflect.Uint: messages.TypeNumber,
	reflect.Uint8: messages.TypeNumber, reflect.Uint16: messages.TypeNumber, reflect.Uint32: messages.TypeNumber,
	reflect.Uint64: messages.TypeNumber, reflect.Float32: messages.TypeNumber, reflect.Float64: messages.TypeNumber,
	reflect.Slice: messages.TypeList, reflect.Array: messages.TypeList,
	reflect.Map: messages.TypeObject, reflect.Struct: messages.TypeObject,
}

func DecodeError(err error) *apperr.Error {
	var tooLarge *http.MaxBytesError
	var syntax *json.SyntaxError
	var mismatch *json.UnmarshalTypeError
	switch {
	case errors.As(err, &tooLarge):
		return apperr.WrapCoded(apperr.KindTooLarge, CodeBodyTooLarge, messages.BodyTooLarge, err)
	case errors.Is(err, io.EOF):
		return apperr.WrapCoded(apperr.KindValidation, CodeInvalidJSON, messages.BodyEmpty, err)
	case errors.Is(err, io.ErrUnexpectedEOF):
		return apperr.WrapCoded(apperr.KindValidation, CodeInvalidJSON, messages.BodyIncomplete, err)
	case errors.As(err, &syntax):
		return apperr.WrapCoded(apperr.KindValidation, CodeInvalidJSON, messages.BodyNotJSON, err)
	case errors.As(err, &mismatch):
		return typeMismatch(mismatch)
	}
	if field, unknown := unknownField(err); unknown {
		return invalidField(field, fmt.Sprintf(messages.FieldUnknown, field), err)
	}
	return apperr.WrapCoded(apperr.KindValidation, CodeInvalidJSON, messages.BodyUnreadable, err)
}

func typeMismatch(mismatch *json.UnmarshalTypeError) *apperr.Error {
	field := clip(mismatch.Field)
	if field == "" {
		return apperr.WrapCoded(apperr.KindValidation, CodeInvalidJSON, messages.BodyWrongShape, mismatch)
	}
	return invalidField(field, fmt.Sprintf(messages.FieldWrongType, field, typeWord(mismatch.Type)), mismatch)
}

func invalidField(field, message string, cause error) *apperr.Error {
	failure := apperr.Invalid(field, message)
	failure.Code = CodeInvalidField
	failure.Cause = cause
	return failure
}

func typeWord(target reflect.Type) string {
	for target != nil && target.Kind() == reflect.Pointer {
		target = target.Elem()
	}
	if target == nil {
		return messages.TypeOther
	}
	if word, known := typeWords[target.Kind()]; known {
		return word
	}
	return messages.TypeOther
}

func unknownField(err error) (string, bool) {
	if err == nil {
		return "", false
	}
	quoted, found := strings.CutPrefix(err.Error(), unknownFieldPrefix)
	if !found {
		return "", false
	}
	field, unquoteErr := strconv.Unquote(quoted)
	if unquoteErr != nil {
		field = quoted
	}
	return clip(field), true
}

func clip(field string) string {
	runes := []rune(field)
	if len(runes) > maxFieldLength {
		return string(runes[:maxFieldLength])
	}
	return field
}
