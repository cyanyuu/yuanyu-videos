package common

import (
	"encoding/json"
	"fmt"
	"io"
)

func Marshal(v any) ([]byte, error)       { return json.Marshal(v) }
func Unmarshal(b []byte, v any) error     { return json.Unmarshal(b, v) }
func DecodeJson(r io.Reader, v any) error { return json.NewDecoder(r).Decode(v) }

// DecodeJsonNumbers retains exact numeric tokens for boundary validation.
func DecodeJsonNumbers(r io.Reader, v any) error {
	decoder := json.NewDecoder(r)
	decoder.UseNumber()
	if err := decoder.Decode(v); err != nil {
		return err
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		return fmt.Errorf("trailing JSON data")
	}
	return nil
}
