// Package validator provides lightweight form validation helpers.
package validator

import "strings"

type Validator struct {
	FieldErrors map[string]string
}

// Valid reports whether validation has recorded any field errors.
func (v *Validator) Valid() bool {
	return len(v.FieldErrors) == 0
}

// AddFieldError records the first validation error for a field.
func (v *Validator) AddFieldError(key, message string) {
	if v.FieldErrors == nil {
		v.FieldErrors = make(map[string]string)
	}
	if _, exists := v.FieldErrors[key]; !exists {
		v.FieldErrors[key] = message
	}
}

// CheckField records an error when a validation condition is false.
func (v *Validator) CheckField(ok bool, key, message string) {
	if !ok {
		v.AddFieldError(key, message)
	}
}

// NotBlank reports whether a string contains non-whitespace content.
func NotBlank(value string) bool {
	return strings.TrimSpace(value) != ""
}

// MaxChars reports whether a string is within a Unicode character limit.
func MaxChars(value string, count int) bool {
	return len([]rune(value)) <= count
}
