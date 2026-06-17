package template

import (
	"encoding/json"
	"fmt"
	"reflect"
	"regexp"
	"strings"
)

type SchemaType string

const (
	SchemaString  SchemaType = "string"
	SchemaNumber SchemaType = "number"
	SchemaInt    SchemaType = "integer"
	SchemaBool   SchemaType = "boolean"
	SchemaArray  SchemaType = "array"
	SchemaObject SchemaType = "object"
)

type SchemaField struct {
	Name        string                 `json:"name"`
	Type        SchemaType             `json:"type"`
	Required    bool                   `json:"required"`
	Default     interface{}            `json:"default,omitempty"`
	Description string                 `json:"description,omitempty"`
	Enum        []interface{}          `json:"enum,omitempty"`
	Pattern     string                 `json:"pattern,omitempty"`
	Min         *float64               `json:"min,omitempty"`
	Max         *float64               `json:"max,omitempty"`
	MinLength   *int                   `json:"minLength,omitempty"`
	MaxLength   *int                   `json:"maxLength,omitempty"`
	Items       *SchemaField           `json:"items,omitempty"`
	Properties  map[string]SchemaField    `json:"properties,omitempty"`
}

type TemplateSchema struct {
	Title       string                 `json:"title"`
	Description string                 `json:"description,omitempty"`
	Fields      []SchemaField          `json:"fields"`
}

type ValidationError struct {
	Field   string `json:"field"`
	Message string `json:"message"`
}

func (s *TemplateSchema) Validate(data map[string]interface{}) ([]ValidationError, map[string]interface{}) {
	errs := make([]ValidationError, 0)
	cleaned := make(map[string]interface{})
	values := data
	if cleaned == nil {
		cleaned = make(map[string]interface{})
	}
	for _, f := range s.Fields {
		v, exists := values[f.Name]
		verrs, v := validateField(f, v, exists, f.Name)
		errs = append(errs, verrs...)
		if !exists {
			if f.Default != nil {
				cleaned[f.Name] = f.Default
			}
		} else {
			cleaned[f.Name] = v
		}
	}
	return errs, cleaned
}

func validateField(f SchemaField, v interface{}, exists bool, path string) ([]ValidationError, interface{}) {
	errs := make([]ValidationError, 0)
	if !exists {
		if f.Required {
			errs = append(errs, ValidationError{Field: path, Message: "required field missing"})
		}
		return errs, v
	}
	if v == nil {
		if f.Required {
			errs = append(errs, ValidationError{Field: path, Message: "cannot be null"})
		}
		return errs, v
	}
	coerced, ok := coerceType(f.Type, v)
	if !ok {
		errs = append(errs, ValidationError{
			Field:   path,
			Message: fmt.Sprintf("expected type %s, got %T", f.Type, v),
		})
		return errs, v
	}
	v = coerced
	switch f.Type {
	case SchemaString:
		s := v.(string)
		if f.MinLength != nil && len([]rune(s)) < *f.MinLength {
			errs = append(errs, ValidationError{Field: path, Message: fmt.Sprintf("min length %d", *f.MinLength)})
		}
		if f.MaxLength != nil && len([]rune(s)) > *f.MaxLength {
			errs = append(errs, ValidationError{Field: path, Message: fmt.Sprintf("max length %d", *f.MaxLength)})
		}
		if f.Pattern != "" {
			if matched, _ := regexp.MatchString(f.Pattern, s); !matched {
				errs = append(errs, ValidationError{Field: path, Message: "pattern mismatch"})
			}
		}
	case SchemaNumber, SchemaInt:
		num, _ := toFloat(v)
		if f.Min != nil && num < *f.Min {
			errs = append(errs, ValidationError{Field: path, Message: fmt.Sprintf("min value %v", *f.Min)})
		}
		if f.Max != nil && num > *f.Max {
			errs = append(errs, ValidationError{Field: path, Message: fmt.Sprintf("max value %v", *f.Max)})
		}
		if f.Type == SchemaInt {
			if num != float64(int64(num)) {
				errs = append(errs, ValidationError{Field: path, Message: "not an integer"})
			}
		}
	case SchemaArray:
		rv := reflect.ValueOf(v)
		if rv.Kind() != reflect.Slice {
			errs = append(errs, ValidationError{Field: path, Message: "expected array"})
			return errs, v
		}
		if f.Items != nil {
			arr := make([]interface{}, rv.Len())
			for i := 0; i < rv.Len(); i++ {
				item := rv.Index(i).Interface()
				ierrs, ival := validateField(*f.Items, item, true, fmt.Sprintf("%s[%d]", path, i))
				errs = append(errs, ierrs...)
				arr[i] = ival
			}
			v = arr
		}
	case SchemaObject:
		m, ok := v.(map[string]interface{})
		if !ok {
			errs = append(errs, ValidationError{Field: path, Message: "expected object"})
			return errs, v
		}
		if f.Properties != nil {
			for pname, pf := range f.Properties {
				pv, pexists := m[pname]
				perrs, pval := validateField(pf, pv, pexists, path+"."+pname)
				errs = append(errs, perrs...)
				if pexists {
					m[pname] = pval
				} else if pf.Default != nil {
					m[pname] = pf.Default
				}
			}
		}
	}
	if len(f.Enum) > 0 {
		found := false
		for _, ev := range f.Enum {
			if reflect.DeepEqual(v, ev) {
				found = true
				break
			}
		}
		if !found {
			errs = append(errs, ValidationError{Field: path, Message: "value not in enum"})
		}
	}
	return errs, v
}

func coerceType(t SchemaType, v interface{}) (interface{}, bool) {
	switch t {
	case SchemaString:
		if s, ok := v.(string); ok {
			return s, true
		}
		return fmt.Sprintf("%v", v), true
	case SchemaNumber:
		if f, ok := toFloat(v); ok {
			return f, true
		}
	case SchemaInt:
		if f, ok := toFloat(v); ok {
			return int64(f), true
		}
	case SchemaBool:
		if b, ok := v.(bool); ok {
			return b, true
		}
		s := strings.ToLower(fmt.Sprintf("%v", v))
		return s == "true" || s == "1" || s == "yes", true
	case SchemaArray:
		if reflect.ValueOf(v).Kind() == reflect.Slice {
			return v, true
		}
	case SchemaObject:
		switch val := v.(type) {
		case map[string]interface{}:
			return v, true
		case map[interface{}]interface{}:
			m := make(map[string]interface{})
			for k, val2 := range val {
				m[fmt.Sprintf("%v", k)] = val2
			}
			return m, true
		case string:
			var m map[string]interface{}
			if err := json.Unmarshal([]byte(val), &m); err == nil {
				return m, true
			}
		}
	}
	return v, false
}

func ParseSchema(data []byte) (*TemplateSchema, error) {
	var s TemplateSchema
	if err := json.Unmarshal(data, &s); err != nil {
		return nil, err
	}
	return &s, nil
}
