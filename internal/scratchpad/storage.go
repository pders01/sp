package scratchpad

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"time"
	"unicode/utf8"
)

const maxDocumentSize = 16 << 20

// Contribution records only bullets newly added by one Append operation.
type Contribution struct {
	ID      string    `json:"id"`
	Date    string    `json:"date"`
	Source  string    `json:"source"`
	Section string    `json:"section"`
	Bullets []string  `json:"bullets"`
	Created time.Time `json:"created"`
}

// strictJSON rejects unknown and duplicate fields, trailing data, and excessive
// nesting rather than silently discarding future data during read/modify/write.
func strictJSON(data []byte, dst any) error {
	if !utf8.Valid(data) {
		return errors.New("JSON contains invalid UTF-8")
	}
	if err := validateJSONSurrogates(data); err != nil {
		return err
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	if err := checkJSONValue(dec, 0); err != nil {
		return err
	}
	if _, err := dec.Token(); err != io.EOF {
		return errors.New("trailing JSON data")
	}
	return decodeValidatedJSON(data, dst)
}

// Only for the exact bytes already checked by strictJSON. A second typed
// projection still needs to reject fields unknown to its schema.
func decodeValidatedJSON(data []byte, dst any) error {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	return dec.Decode(dst)
}

// encoding/json replaces unpaired UTF-16 escapes with U+FFFD without error.
// Reject those escapes before decoding so migration cannot silently lose text.
func validateJSONSurrogates(data []byte) error {
	inString := false
	for i := 0; i < len(data); i++ {
		if data[i] == '"' {
			inString = !inString
			continue
		}
		if !inString || data[i] != '\\' {
			continue
		}
		if i+1 >= len(data) {
			return errors.New("truncated JSON escape")
		}
		if data[i+1] != 'u' {
			i++ // Includes escaped quotes and literal backslashes.
			continue
		}
		if i+6 > len(data) {
			return errors.New("truncated JSON Unicode escape")
		}
		value, err := strconv.ParseUint(string(data[i+2:i+6]), 16, 16)
		if err != nil {
			return errors.New("invalid JSON Unicode escape")
		}
		switch {
		case value >= 0xd800 && value <= 0xdbff:
			if i+12 > len(data) || data[i+6] != '\\' || data[i+7] != 'u' {
				return errors.New("unpaired JSON high surrogate")
			}
			low, err := strconv.ParseUint(string(data[i+8:i+12]), 16, 16)
			if err != nil || low < 0xdc00 || low > 0xdfff {
				return errors.New("invalid JSON surrogate pair")
			}
			i += 11
		case value >= 0xdc00 && value <= 0xdfff:
			return errors.New("unpaired JSON low surrogate")
		default:
			i += 5
		}
	}
	return nil
}

func checkJSONValue(dec *json.Decoder, depth int) error {
	if depth > 32 {
		return errors.New("JSON nesting too deep")
	}
	tok, err := dec.Token()
	if err != nil {
		return err
	}
	delim, ok := tok.(json.Delim)
	if !ok {
		return nil
	}
	switch delim {
	case '{':
		seen := map[string]bool{}
		for dec.More() {
			key, tokenErr := dec.Token()
			if tokenErr != nil {
				return tokenErr
			}
			name, ok := key.(string)
			if !ok || seen[name] {
				return errors.New("invalid or duplicate JSON field")
			}
			// encoding/json matches struct fields case-insensitively, while
			// format dispatch uses exact names. Reject aliases (including
			// Unicode case-fold aliases) before either decoder can disagree.
			if name == "" {
				return errors.New("empty JSON field name")
			}
			for _, c := range name {
				if (c < 'a' || c > 'z') && (c < '0' || c > '9') && c != '_' {
					return errors.New("JSON field names must use canonical lowercase ASCII spelling")
				}
			}
			seen[name] = true
			if valueErr := checkJSONValue(dec, depth+1); valueErr != nil {
				return valueErr
			}
		}
	case '[':
		for dec.More() {
			if valueErr := checkJSONValue(dec, depth+1); valueErr != nil {
				return valueErr
			}
		}
	default:
		return errors.New("invalid JSON delimiter")
	}
	_, err = dec.Token()
	return err
}

func readBounded(path string, limit int) ([]byte, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, errors.New("SP data must be a regular file, not a symlink or special file")
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, int64(limit)+1))
	if err != nil {
		return nil, err
	}
	if len(data) > limit {
		return nil, errors.New("file exceeds size limit")
	}
	return data, nil
}

func publish(filename string, data []byte, syncDir func(string) error) error {
	dir := filepath.Dir(filename)
	tmp, err := os.CreateTemp(dir, ".sp-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	defer tmp.Close()
	if _, writeErr := tmp.Write(data); writeErr != nil {
		return writeErr
	}
	if syncErr := tmp.Sync(); syncErr != nil {
		return syncErr
	}
	if closeErr := tmp.Close(); closeErr != nil {
		return closeErr
	}

	if err := os.Rename(tmp.Name(), filename); err != nil {
		return err
	}
	if err := syncDir(dir); err != nil {
		return fmt.Errorf("%w: sync storage directory: %w", ErrDurabilityUnconfirmed, err)
	}
	return nil
}
