package ssr

import (
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"strconv"
	"strings"
)

// FieldErrors maps form field names to messages. The zero value is usable
// in templates: {{with .Data.Errors.Get "username"}}…{{end}}.
type FieldErrors map[string]string

// Add records a message for field, keeping the first one.
func (e *FieldErrors) Add(field, message string) {
	if *e == nil {
		*e = FieldErrors{}
	}
	if _, ok := (*e)[field]; !ok {
		(*e)[field] = message
	}
}

// Has reports whether field has an error.
func (e FieldErrors) Has(field string) bool { _, ok := e[field]; return ok }

// Get returns field's message, or "".
func (e FieldErrors) Get(field string) string { return e[field] }

// Any reports whether there are errors.
func (e FieldErrors) Any() bool { return len(e) > 0 }

// Decode fills the struct dst points to from the request's form. Fields
// are matched by `form:"name"` tags; `form:"name,trim"` trims spaces.
// Supported types: string, bool (checkboxes: on/true/1/yes), int, int64,
// []string. Values that don't convert become field errors; err is only for
// an unreadable body or an unsupported destination.
func Decode(r *http.Request, dst any) (FieldErrors, error) {
	v := reflect.ValueOf(dst)
	if v.Kind() != reflect.Pointer || v.Elem().Kind() != reflect.Struct {
		return nil, errors.New("ssr: Decode needs a pointer to a struct")
	}
	if err := parseForm(r); err != nil {
		return nil, err
	}
	var errs FieldErrors
	v = v.Elem()
	for i := range v.NumField() {
		f := v.Type().Field(i)
		tag, ok := f.Tag.Lookup("form")
		if !ok || tag == "-" {
			continue
		}
		name, opts, _ := strings.Cut(tag, ",")
		vals := r.Form[name]
		val := ""
		if len(vals) > 0 {
			val = vals[0]
		}
		if opts == "trim" {
			val = strings.TrimSpace(val)
		}
		fv := v.Field(i)
		switch {
		case fv.Kind() == reflect.String:
			fv.SetString(val)
		case fv.Kind() == reflect.Bool:
			switch strings.ToLower(val) {
			case "on", "true", "1", "yes":
				fv.SetBool(true)
			default:
				fv.SetBool(false)
			}
		case fv.Kind() == reflect.Int || fv.Kind() == reflect.Int64:
			if val == "" {
				fv.SetInt(0)
				continue
			}
			n, err := strconv.ParseInt(val, 10, 64)
			if err != nil {
				errs.Add(name, "Must be a whole number")
				continue
			}
			fv.SetInt(n)
		case fv.Kind() == reflect.Slice && fv.Type().Elem().Kind() == reflect.String:
			fv.Set(reflect.ValueOf(append([]string(nil), vals...)).Convert(fv.Type()))
		default:
			return nil, fmt.Errorf("ssr: field %s: unsupported type %s", f.Name, fv.Type())
		}
	}
	return errs, nil
}

// maxForm caps what Decode reads. Uploads belong in modules/files.
const maxForm = 1 << 20

func parseForm(r *http.Request) error {
	r.Body = http.MaxBytesReader(nil, r.Body, maxForm)
	if strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/form-data") {
		if err := r.ParseMultipartForm(maxForm); err != nil { //nolint:gosec // body capped by MaxBytesReader above
			return fmt.Errorf("ssr: reading form: %w", err)
		}
		return nil
	}
	if err := r.ParseForm(); err != nil {
		return fmt.Errorf("ssr: reading form: %w", err)
	}
	return nil
}
