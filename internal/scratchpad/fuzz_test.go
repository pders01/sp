package scratchpad

import (
	"bytes"
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"
)

const fuzzLimit = 64 << 10

func FuzzStrictJSONCanonicalRoundtrip(f *testing.F) {
	for _, seed := range []string{
		`{"version":3,"date":"2024-02-29","content":"α\nβ","created":"2024-02-29T01:02:03.123456789+02:00","modified":"2024-02-29T02:03:04Z","applied_templates":["x","x",""]}`,
		`{"version":3,"date":"2024-02-29","content":"\ud83d\ude00 and literal �","created":"2024-02-29T00:00:00+00:00","applied_templates":[]}`,
		`{"version":3,"date":"2024-02-29","content":""}`,
		`{"content":"a","content":"b"}`, `{"Content":"alias"}`,
		`{"content":"a"} {}`, `{"future_field":true}`, `null`,
	} {
		f.Add([]byte(seed))
	}
	f.Add([]byte{'"', 0xff, '"'})
	f.Add([]byte(strings.Repeat("[", 34) + "0" + strings.Repeat("]", 34)))
	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) > fuzzLimit {
			return
		}
		var document Scratchpad
		if err := strictJSON(data, &document); err != nil {
			return
		}
		canonical, err := json.Marshal(document)
		if err != nil {
			t.Fatalf("accepted document cannot be serialized: %v", err)
		}
		var again Scratchpad
		if decodeErr := strictJSON(canonical, &again); decodeErr != nil {
			t.Fatalf("canonical document rejected: %v", decodeErr)
		}
		if document.Version != again.Version || document.Date != again.Date || document.Content != again.Content || !document.Created.Equal(again.Created) || !document.Modified.Equal(again.Modified) || !slices.Equal(document.AppliedTemplates, again.AppliedTemplates) {
			t.Fatal("canonical roundtrip changed decoded page fields")
		}
		stable, err := json.Marshal(again)
		if err != nil || !bytes.Equal(canonical, stable) {
			t.Fatalf("canonical JSON is not stable: %v", err)
		}
		if err := strictJSON(append(append([]byte(nil), canonical...), []byte(" null")...), &again); err == nil {
			t.Fatal("accepted trailing JSON value")
		}
		for _, prefix := range []string{
			`{"content":"duplicate",`, `{"\u0063ontent":"escaped duplicate",`,
			`{"Content":"case alias",`, `{"future_field":true,`,
		} {
			invalid := append([]byte(prefix), canonical[1:]...)
			if err := strictJSON(invalid, &again); err == nil {
				t.Fatalf("accepted forbidden JSON prefix %s", prefix)
			}
		}
	})
}

func FuzzAppendBullets(f *testing.F) {
	for _, seed := range []struct{ content, section, first, second string }{
		{"", "Updates", "one", "one"},
		{"### Updates", "Updates", "one", "two"},
		{"intro\r\n### Updates\r\n- one\r\n### Other\r\nkeep", "Updates", "one", "two"},
		{"### Updates\n```md\n- one\n### Other\n```\n#### Detail\n- two\n## End\n", "Updates", "one", "two"},
		{"~~~\n### Updates\n~~~\n", "Updates", "one", "two"},
		{"### Updates\n    - one\n", "Updates", "one", "two"},
		{"### Updates\n### Updates\n", "Updates", "one", "two"},
		{"### Updates\n```\nunclosed", "Updates", "one", "two"},
	} {
		f.Add(seed.content, seed.section, seed.first, seed.second)
	}
	f.Fuzz(func(t *testing.T, content, section, first, second string) {
		if len(content) > fuzzLimit || len(section) > fuzzLimit || len(first) > fuzzLimit || len(second) > fuzzLimit || len(content)+len(section)+len(first)+len(second) > fuzzLimit {
			return
		}
		// appendBullets is internal: use the same validated inputs as Append.
		if !utf8.ValidString(content) || validateSection(section) != nil {
			return
		}
		bullets := []string{first, second}
		for i := range bullets {
			var err error
			bullets[i], err = normalizeBullet(bullets[i])
			if err != nil {
				return
			}
		}
		out, added, err := appendBullets(content, section, bullets)
		if err != nil { // Ambiguous headings/unclosed fences are valid rejections.
			return
		}
		if len(added) == 0 && out != content {
			t.Fatal("dedup-only append changed formatting")
		}
		seen := map[string]bool{}
		for _, bullet := range added {
			if seen[bullet] || (bullet != bullets[0] && bullet != bullets[1]) {
				t.Fatal("added bullets are duplicated or were not requested")
			}
			seen[bullet] = true
		}
		// Successful appends are one insertion, never a rewrite of any of
		// the original bytes (including CRLFs, whitespace, and final newline).
		delta := len(out) - len(content)
		if delta < 0 {
			t.Fatal("append removed content")
		}
		prefix := 0
		for prefix < len(content) && out[prefix] == content[prefix] {
			prefix++
		}
		if out[prefix+delta:] != content[prefix:] {
			t.Fatal("append changed original bytes instead of inserting a block")
		}
		repeated, repeatAdded, err := appendBullets(out, section, bullets)
		if err != nil || repeated != out || len(repeatAdded) != 0 {
			t.Fatalf("exact repeat is not a no-op: %v (added %d)", err, len(repeatAdded))
		}
	})
}
