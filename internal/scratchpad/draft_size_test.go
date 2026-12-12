package scratchpad

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestDraftStringSizeMatchesJSON(t *testing.T) {
	var ascii strings.Builder
	for r := rune(0); r < 128; r++ {
		ascii.WriteRune(r)
	}
	for _, text := range []string{"", ascii.String(), "\u2028\u2029", "é筆🙂\t\r\n<&>\"\\", strings.Repeat("&", 1024)} {
		encoded, err := json.Marshal(text)
		if err != nil {
			t.Fatal(err)
		}
		size := len(encoded) - 2
		if !fitsJSONString(text, size) || fitsJSONString(text, size-1) {
			t.Fatalf("draft budget does not match JSON for %d raw bytes", len(text))
		}
	}
}

func TestPrivateDraftBudgetIncludesEnvelopeAndTemplateHistory(t *testing.T) {
	applied := []string{"one", "two & three"}
	stamp := time.Date(2026, 1, 15, 0, 0, 0, 123456789, time.FixedZone("", -3600))
	header, err := json.Marshal(privateDocument{Version: 2, Date: "2026-01-15", Created: stamp, Modified: stamp, AppliedTemplates: applied})
	if err != nil {
		t.Fatal(err)
	}
	validate := PrivateDraftValidator(applied)
	text := strings.Repeat("x", maxPrivateSize-len(header))
	if err := validate(text); err != nil {
		t.Fatal(err)
	}
	if validate(text+"x") == nil || validate(text[1:]+"&") == nil {
		t.Fatal("accepted a draft too large to serialize")
	}
	if err := PrivateDraftValidator(nil)(text + "x"); err != nil {
		t.Fatal("recovery without template history has room for this text")
	}
}
