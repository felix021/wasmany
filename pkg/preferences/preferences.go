// Package preferences carries opaque, runtime-encoded values across Worker
// restarts. Numeric values stay inside strings to preserve 64-bit integers.
package preferences

type Snapshot map[string]map[string]string

// A nil value deletes one key. Clear precedes all writes in the same edit.
type Edit struct {
	Scope  string             `json:"scope"`
	Clear  bool               `json:"clear,omitempty"`
	Values map[string]*string `json:"values"`
}

type Save func(Edit)

func (save Save) Set(scope, key string, value *string) {
	if save != nil {
		save(Edit{Scope: scope, Values: map[string]*string{key: value}})
	}
}
