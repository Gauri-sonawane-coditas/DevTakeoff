// Package deps contains dependency-graph ordering, TCP health probes and
// port-conflict checks.
package deps

import (
	"context"
	"errors"
	"fmt"
	"net"
	"sort"
	"strconv"
	"strings"
	"time"
)

// CycleError reports a dependency cycle.
type CycleError struct {
	Cycle []string // e.g. [a b c a]
}

func (e *CycleError) Error() string {
	return "dependency cycle: " + strings.Join(e.Cycle, " -> ")
}

// ErrCycle can be matched with errors.Is.
var ErrCycle = errors.New("dependency cycle")

// Is makes errors.Is(err, ErrCycle) work.
func (e *CycleError) Is(target error) bool { return target == ErrCycle }

// TopoSort returns nodes ordered so that every node comes after the nodes it
// depends on. edges[n] lists the dependencies of n; edges to names that are
// not in nodes are ignored (they are external dependencies). The order is
// deterministic (alphabetical among nodes that are ready at the same time).
func TopoSort(nodes []string, edges map[string][]string) ([]string, error) {
	set := make(map[string]bool, len(nodes))
	for _, n := range nodes {
		set[n] = true
	}
	indeg := make(map[string]int, len(nodes))
	dependents := make(map[string][]string)
	for _, n := range nodes {
		indeg[n] += 0
		seen := map[string]bool{}
		for _, d := range edges[n] {
			if !set[d] || seen[d] {
				continue
			}
			seen[d] = true
			indeg[n]++
			dependents[d] = append(dependents[d], n)
		}
	}
	var ready []string
	for n, d := range indeg {
		if d == 0 {
			ready = append(ready, n)
		}
	}
	sort.Strings(ready)
	order := make([]string, 0, len(set))
	for len(ready) > 0 {
		n := ready[0]
		ready = ready[1:]
		order = append(order, n)
		var next []string
		for _, m := range dependents[n] {
			indeg[m]--
			if indeg[m] == 0 {
				next = append(next, m)
			}
		}
		ready = append(ready, next...)
		sort.Strings(ready)
	}
	if len(order) < len(set) {
		return nil, &CycleError{Cycle: findCycle(nodes, edges, set)}
	}
	return order, nil
}

func findCycle(nodes []string, edges map[string][]string, set map[string]bool) []string {
	const (
		white = iota
		grey
		black
	)
	color := map[string]int{}
	var stack []string
	var cycle []string
	var visit func(n string) bool
	visit = func(n string) bool {
		color[n] = grey
		stack = append(stack, n)
		deps := append([]string(nil), edges[n]...)
		sort.Strings(deps)
		for _, d := range deps {
			if !set[d] {
				continue
			}
			switch color[d] {
			case grey:
				for i, s := range stack {
					if s == d {
						cycle = append(append([]string(nil), stack[i:]...), d)
						return true
					}
				}
			case white:
				if visit(d) {
					return true
				}
			}
		}
		stack = stack[:len(stack)-1]
		color[n] = black
		return false
	}
	sorted := append([]string(nil), nodes...)
	sort.Strings(sorted)
	for _, n := range sorted {
		if color[n] == white && visit(n) {
			return cycle
		}
	}
	return nil
}

// Closure returns the selected nodes plus everything they transitively depend
// on (only nodes that exist in known).
func Closure(selected []string, edges map[string][]string, known map[string]bool) []string {
	seen := map[string]bool{}
	var out []string
	var walk func(string)
	walk = func(n string) {
		if seen[n] || !known[n] {
			return
		}
		seen[n] = true
		out = append(out, n)
		for _, d := range edges[n] {
			walk(d)
		}
	}
	for _, s := range selected {
		walk(s)
	}
	sort.Strings(out)
	return out
}

// ProbeTCP dials host:port and reports an error if it is not reachable.
func ProbeTCP(ctx context.Context, host string, port int, timeout time.Duration) error {
	if port < 1 || port > 65535 {
		return fmt.Errorf("invalid port %d", port)
	}
	if host == "" {
		host = "127.0.0.1"
	}
	d := net.Dialer{Timeout: timeout}
	conn, err := d.DialContext(ctx, "tcp", net.JoinHostPort(host, strconv.Itoa(port)))
	if err != nil {
		return err
	}
	return conn.Close()
}

// PortInUse reports whether something is already listening on 127.0.0.1:port
// (or the port cannot be bound for another reason).
func PortInUse(port int) bool {
	if port < 1 || port > 65535 {
		return false
	}
	ln, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
	if err != nil {
		return true
	}
	_ = ln.Close()
	return false
}

// PortClaim is a port requested by a named owner.
type PortClaim struct {
	Owner string
	Port  int
}

// PortConflict is a port claimed by more than one owner.
type PortConflict struct {
	Port   int
	Owners []string
}

// FindPortConflicts returns ports claimed by more than one owner, sorted by port.
func FindPortConflicts(claims []PortClaim) []PortConflict {
	byPort := map[int][]string{}
	for _, c := range claims {
		if c.Port <= 0 {
			continue
		}
		byPort[c.Port] = append(byPort[c.Port], c.Owner)
	}
	var out []PortConflict
	for p, owners := range byPort {
		if len(owners) > 1 {
			sort.Strings(owners)
			out = append(out, PortConflict{Port: p, Owners: owners})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Port < out[j].Port })
	return out
}
