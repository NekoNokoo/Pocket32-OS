package protocol

const MaxShortcuts = 32

type Shortcut struct {
	ID     string   `json:"id"`
	Label  string   `json:"label"`
	Keys   []string `json:"keys"`
	Device bool     `json:"device"`
}

type ShortcutCatalog struct {
	Revision  uint64     `json:"revision"`
	Shortcuts []Shortcut `json:"shortcuts"`
}

type ShortcutOptions struct {
	Catalog ShortcutCatalog `json:"catalog"`
	Keys    []string        `json:"keys"`
}
