package embeddedvim

import (
	"encoding/json"
	"errors"
	"testing"
)

func TestLinkedAssetsRejectIncompatibleManifestAndModifiedCode(t *testing.T) {
	a, err := bundledAssets()
	if err != nil {
		t.Fatal("valid linked program rejected")
	}
	data, err := bundled.ReadFile("assets/manifest.json")
	if err != nil {
		t.Fatal(err)
	}
	var manifest map[string]any
	if json.Unmarshal(data, &manifest) != nil {
		t.Fatal("invalid linked manifest")
	}
	for _, version := range []int{1, 2, 4} {
		manifest["formatVersion"] = version
		modified, marshalErr := json.Marshal(manifest)
		if marshalErr != nil || !errors.Is(validateAssets(modified, a.Wasm, a.Guest), ErrAssets) {
			t.Fatal("incompatible public snapshot ABI accepted")
		}
	}
	for _, program := range [][]byte{a.Wasm, a.Guest} {
		program[0] ^= 1
		if !errors.Is(validateAssets(data, a.Wasm, a.Guest), ErrAssets) {
			t.Fatal("changed program passed linked digest checks")
		}
		program[0] ^= 1
	}
}
