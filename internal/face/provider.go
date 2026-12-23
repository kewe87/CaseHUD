package face

import (
	"strings"

	"github.com/kewe87/casehud/internal/metrics"
)

// prefix marks a source that names a value of the face.
const prefix = "Face/"

// provider resolves "Face/<id>" from one face and everything else from base.
type provider struct {
	metrics.Provider // the sensors: Refresh and All
	m                *Manager
	owner, id        string
}

// Provider returns the readings a layout of the face id of owner sees: its
// values as "Face/<id>" on top of the sensors of base. The values are read at
// each Get, so they are gone once the face ends. All lists the sensors only.
func (m *Manager) Provider(owner, id string, base metrics.Provider) metrics.Provider {
	return provider{base, m, owner, id}
}

// Get implements metrics.Provider.
func (p provider) Get(source string) (metrics.Reading, bool) {
	alts := strings.Split(source, "|")
	own := false
	for i := range alts {
		alts[i] = strings.TrimSpace(alts[i])
		own = own || strings.HasPrefix(alts[i], prefix)
	}
	if !own {
		return p.Provider.Get(source)
	}
	for _, alt := range alts {
		name, ok := strings.CutPrefix(alt, prefix)
		switch {
		case ok:
			if v, found := p.m.value(p.owner, p.id, name); found {
				return metrics.Reading{Key: alt, Path: alt, Value: v.Num, Unit: v.Unit, Text: v.Text}, true
			}
		case alt != "":
			if r, found := p.Provider.Get(alt); found {
				return r, true
			}
		}
	}
	return metrics.Reading{}, false
}
