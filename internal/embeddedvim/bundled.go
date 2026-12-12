package embeddedvim

import (
	"context"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"

	"github.com/pders01/sp/internal/editorcore"
)

// Public immutable program artifacts only; no documents, keys or configuration.
//
//go:embed assets/qjs.wasm assets/guest.js assets/manifest.json assets/licenses
var bundled embed.FS

//go:generate node ../../scripts/embedded-vim/build-bundle.js assets

var ErrAssets = errors.New("embedded Vim: rebuild the pinned public assets")

type assets struct{ Wasm, Guest []byte }

// CheckBundledAssets validates the linked program before prompting for a key.
func CheckBundledAssets() error {
	_, err := bundledAssets()
	return err
}

func bundledAssets() (assets, error) {
	manifest, err := bundled.ReadFile("assets/manifest.json")
	if err != nil {
		return assets{}, ErrAssets
	}
	wasm, err := bundled.ReadFile("assets/qjs.wasm")
	if err != nil {
		return assets{}, ErrAssets
	}
	guest, err := bundled.ReadFile("assets/guest.js")
	if err != nil {
		return assets{}, ErrAssets
	}
	if err := validateAssets(manifest, wasm, guest); err != nil {
		return assets{}, err
	}
	return assets{Wasm: wasm, Guest: guest}, nil
}

func validateAssets(manifest, wasm, guest []byte) error {
	var m struct {
		FormatVersion int                           `json:"formatVersion"`
		Bundle        struct{ File, SHA256 string } `json:"bundle"`
		Core          struct{ SHA256 string }       `json:"core"`
	}
	if json.Unmarshal(manifest, &m) != nil || m.FormatVersion != 3 || m.Bundle.File != "guest.js" || m.Core.SHA256 != "a8c2887193e966a6d1c4acf01105a0b6e8ed11e8ff26dfe3bb8a898649efe650" {
		return ErrAssets
	}
	if len(wasm) > 2<<20 || len(guest) == 0 || len(guest) > 2<<20 {
		return ErrAssets
	}
	w, g := sha256.Sum256(wasm), sha256.Sum256(guest)
	if hex.EncodeToString(w[:]) != RuntimeSHA256 || hex.EncodeToString(g[:]) != m.Bundle.SHA256 {
		return ErrAssets
	}
	return nil
}

// OpenBundledUI is the opt-in in-memory application adapter. It supplies NO OS
// enforcement and is not Driver.OpenProtected. The caller owns the returned UI
// on partial failure; persistence still belongs to privateedit, never the guest.
func OpenBundledUI(ctx context.Context, options editorcore.Options, text string) (editorcore.UI, error) {
	// Reject before creating an editable owner/guest. Canonical bytes stay in
	// the manager; no silent truncation, fallback or recovery publication.
	if !validText(text) {
		return nil, ErrInput
	}
	a, err := bundledAssets()
	if err != nil {
		return nil, err
	}
	return openUI(ctx, a.Wasm, a.Guest, options, text)
}
