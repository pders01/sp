package privateedit

import "github.com/pders01/sp/internal/scratchpad"

type managerStore struct {
	prepared *scratchpad.PrivateEdit
}

func (s managerStore) save(original, content string) error {
	return s.prepared.Save(original, content)
}

func (s managerStore) recover(content string) (string, error) {
	return s.prepared.SealRecovery(content)
}
