package request

import (
	"encoding/json"
	"errors"
	"io"

	"users-api/internal/core/errors"
)

const MaxJSONBodyBytes = 64 << 10

var ErrInvalidJSON = errors.New("invalid JSON object")

type JSONField struct {
	Name        string
	Destination any
	Type        string
}

func DecodeObject(body io.Reader, expected ...JSONField) error {
	decoder := json.NewDecoder(body)
	var fields map[string]json.RawMessage
	if err := decoder.Decode(&fields); err != nil || fields == nil || decoder.Decode(new(json.RawMessage)) != io.EOF {
		return ErrInvalidJSON
	}

	for _, field := range expected {
		value, present := fields[field.Name]
		if !present {
			continue
		}
		if string(value) == "null" || json.Unmarshal(value, field.Destination) != nil {
			return &domainerr.ValidationError{
				Field: field.Name, Message: "Use a JSON " + field.Type + ".",
			}
		}
		delete(fields, field.Name)
	}
	if len(fields) != 0 {
		return ErrInvalidJSON
	}
	return nil
}
