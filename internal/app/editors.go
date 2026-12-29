package app

import (
	"fmt"

	"github.com/pders01/sp/internal/scratchpad"
	"github.com/pders01/sp/internal/tui"
)

// Compare the reviewed Markdown before saving the latest revision.
func makeExternalSaver(mgr *scratchpad.Manager) tui.Saver {
	return func(date, original, content string) error {
		sp, err := mgr.GetByDate(date)
		if err != nil {
			return err
		}
		if sp.Content != original {
			return fmt.Errorf("%w: %s; reload before retrying", scratchpad.ErrConflict, date)
		}
		sp.Content = content
		return mgr.Save(sp)
	}
}
