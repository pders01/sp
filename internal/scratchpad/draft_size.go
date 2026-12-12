package scratchpad

import (
	"encoding/json"
	"errors"
	"time"
)

// PrivateDraftValidator budgets the serialized private document, not just raw
// Markdown. Reserve full precision timestamps with numeric offsets. Recovery
// uses the same envelope without template IDs. Publication still checks the
// current metadata and the combined daily file (including shared updates).
func PrivateDraftValidator(applied []string) func(string) error {
	stamp := time.Date(2000, 1, 1, 0, 0, 0, 999999999, time.FixedZone("", 3600))
	header, err := json.Marshal(privateDocument{
		Version: 2, Date: "2000-01-01", Created: stamp, Modified: stamp, AppliedTemplates: applied,
	})
	budget := maxPrivateSize - len(header)
	return func(content string) error {
		if err != nil {
			return err
		}
		if !fitsJSONString(content, budget) {
			return errors.New("private Markdown exceeds the 8 MiB encoded document limit; input rejected")
		}
		return nil
	}
}

// Match encoding/json.Marshal's string escaping for valid UTF-8, excluding
// the quotes already counted in the header. Avoid serializing a multi-MiB
// document on each keystroke. No input byte expands to more than six bytes.
func fitsJSONString(s string, budget int) bool {
	if len(s)*6 <= budget {
		return true
	}
	remaining := budget - len(s)
	if remaining < 0 {
		return false
	}
	for _, r := range s {
		switch r {
		case '"', '\\', '\b', '\f', '\n', '\r', '\t':
			remaining--
		case '\u2028', '\u2029':
			remaining -= 3
		default:
			if r < 0x20 || r == '<' || r == '>' || r == '&' {
				remaining -= 5
			}
		}
		if remaining < 0 {
			return false
		}
	}
	return true
}
