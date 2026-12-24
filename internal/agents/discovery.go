package agents

import (
	"os/exec"
	"strings"
)

// Status describes a catalog agent along with discovered binary availability.
type Status struct {
	Agent     Agent
	Available bool
	Path      string
}

// ResolveBinary returns the resolved binary path for a command, if present on PATH.
func (a Agent) ResolveBinary() (string, bool) {
	fields := strings.Fields(a.Command)
	if len(fields) == 0 {
		return "", false
	}
	p, err := exec.LookPath(fields[0])
	if err != nil {
		return "", false
	}
	return p, true
}

// DiscoverAll checks PATH availability for every bundled agent.
func DiscoverAll() []Status {
	cat := Catalog()
	out := make([]Status, len(cat))
	for i, a := range cat {
		p, ok := a.ResolveBinary()
		out[i] = Status{Agent: a, Available: ok, Path: p}
	}
	return out
}

// Filter filters catalog agents by search query and optional installed-only mode.
// Ready agents are floated to the top when avail is provided so installed tools
// are immediately reachable.
func Filter(cat []Agent, avail map[string]bool, query string, installedOnly bool) []Agent {
	q := strings.ToLower(strings.TrimSpace(query))
	if strings.HasPrefix(q, ":") {
		q = ""
	}
	var ready, missing []Agent
	for _, a := range cat {
		isReady := avail[a.Identity]
		if installedOnly && !isReady {
			continue
		}
		if q != "" {
			hay := strings.ToLower(a.Name + " " + a.ShortName + " " + a.Identity + " " + a.Description + " " + a.Type)
			if !strings.Contains(hay, q) {
				continue
			}
		}
		if isReady {
			ready = append(ready, a)
		} else {
			missing = append(missing, a)
		}
	}
	return append(ready, missing...)
}
