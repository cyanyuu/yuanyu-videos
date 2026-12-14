package relay

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"mime/multipart"
	"strconv"
	"strings"

	"yuanyu-studio/backend/internal/common"
)

const maxImageN int64 = 128
const maxTaskDurationSeconds int64 = 3600
const maxTokensLimit int64 = 1073741823

func billingQuantity(key string, value any) error {
	minimum, maximum := int64(0), int64(0)
	switch key {
	case "n":
		minimum, maximum = 1, maxImageN
	case "seconds", "duration":
		minimum, maximum = 1, maxTaskDurationSeconds
	case "max_tokens", "max_completion_tokens", "max_output_tokens":
		maximum = maxTokensLimit
	default:
		return nil
	}
	if value == nil {
		return nil
	}
	var raw string
	switch number := value.(type) {
	case json.Number:
		raw = string(number)
	case string:
		raw = number
	default:
		return errors.New("Invalid generation quantity: " + key)
	}
	n, e := strconv.ParseInt(raw, 10, 64)
	if e != nil || n < minimum || n > maximum {
		return errors.New("Generation quantity out of range: " + key)
	}
	return nil
}
func billingFields(value any) error {
	switch v := value.(type) {
	case map[string]any:
		// Tool definitions contain JSON Schema objects whose property names can
		// match billing fields (for example, a video tool's `seconds` property).
		// They describe arguments and are not submitted quantities.
		if schemaType, ok := v["type"].(string); ok && (schemaType == "object" || schemaType == "array" || schemaType == "string" || schemaType == "number" || schemaType == "integer" || schemaType == "boolean") {
			if _, hasProperties := v["properties"]; hasProperties || schemaType != "object" {
				return nil
			}
		}
		for key, child := range v {
			if e := billingQuantity(key, child); e != nil {
				return e
			}
			if e := billingFields(child); e != nil {
				return e
			}
		}
	case []any:
		for _, child := range v {
			if e := billingFields(child); e != nil {
				return e
			}
		}
	}
	return nil
}
func validateRelayBody(data []byte, contentType string) error {
	media, parameters, e := mime.ParseMediaType(contentType)
	if e != nil {
		return errors.New("Invalid content type")
	}
	switch media {
	case "application/json":
		var value any
		if common.DecodeJsonNumbers(bytes.NewReader(data), &value) != nil {
			return errors.New("Invalid JSON request")
		}
		if _, ok := value.(map[string]any); !ok {
			return errors.New("JSON object required")
		}
		return billingFields(value)
	case "multipart/form-data":
		reader := multipart.NewReader(bytes.NewReader(data), parameters["boundary"])
		for {
			part, e := reader.NextPart()
			if errors.Is(e, io.EOF) {
				return nil
			}
			if e != nil {
				return errors.New("Invalid multipart request")
			}
			if part.FileName() != "" {
				part.Close()
				continue
			}
			b, e := io.ReadAll(io.LimitReader(part, 1<<20+1))
			part.Close()
			if e != nil || len(b) > 1<<20 {
				return errors.New("Invalid multipart field")
			}
			key := part.FormName()
			switch key {
			case "n", "seconds", "duration", "max_tokens", "max_completion_tokens", "max_output_tokens":
				if e = billingQuantity(key, json.Number(strings.TrimSpace(string(b)))); e != nil {
					return e
				}
			case "metadata", "parameters":
				var value any
				if common.DecodeJsonNumbers(bytes.NewReader(b), &value) != nil {
					return errors.New("Invalid multipart metadata")
				}
				if e = billingFields(value); e != nil {
					return e
				}
			}
		}
	default:
		return errors.New("Unsupported request content type")
	}
}
