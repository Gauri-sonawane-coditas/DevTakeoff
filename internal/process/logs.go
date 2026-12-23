package process

import (
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/devtakeoff/devtakeoff/internal/domain"
)

// LogQuery filters buffered log lines.
type LogQuery struct {
	Services []string // empty = all services
	Stream   string   // empty = all streams
	Q        string   // case-insensitive substring
	Since    int64    // only lines with seq > Since
	Limit    int      // keep the most recent Limit lines (0 = DefaultLogLimit)
}

// Log query limits.
const (
	DefaultLogLimit = 1000
	MaxLogLimit     = 20000
)

type logKey struct {
	project int64
	service string
}

type ring struct {
	lines []domain.LogLine
	start int
	n     int
}

func (r *ring) push(l domain.LogLine) {
	if r.n < len(r.lines) {
		r.lines[(r.start+r.n)%len(r.lines)] = l
		r.n++
		return
	}
	r.lines[r.start] = l
	r.start = (r.start + 1) % len(r.lines)
}

func (r *ring) each(fn func(domain.LogLine)) {
	for i := 0; i < r.n; i++ {
		fn(r.lines[(r.start+i)%len(r.lines)])
	}
}

type logSub struct {
	project  int64
	services map[string]bool
	ch       chan domain.LogLine
}

// LogStore keeps a bounded ring buffer of lines per service, assigns a global
// monotonic sequence number and fans lines out to subscribers.
type LogStore struct {
	mu      sync.RWMutex
	size    int
	seq     int64
	buffers map[logKey]*ring
	subs    map[int]*logSub
	nextSub int
	dropped int64
	now     func() time.Time
}

// NewLogStore creates a store keeping size lines per service.
func NewLogStore(size int) *LogStore {
	if size <= 0 {
		size = 5000
	}
	return &LogStore{size: size, buffers: map[logKey]*ring{}, subs: map[int]*logSub{}, now: time.Now}
}

// Append stores a line (already redacted by the caller) and notifies
// subscribers without blocking.
func (s *LogStore) Append(project int64, service, stream, text string) domain.LogLine {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.seq++
	line := domain.LogLine{Seq: s.seq, Service: service, Stream: stream, Time: s.now().UTC(), Text: text}
	k := logKey{project, service}
	r := s.buffers[k]
	if r == nil {
		r = &ring{lines: make([]domain.LogLine, s.size)}
		s.buffers[k] = r
	}
	r.push(line)
	for _, sub := range s.subs {
		if sub.project != project || (len(sub.services) > 0 && !sub.services[service]) {
			continue
		}
		select {
		case sub.ch <- line:
		default:
			s.dropped++ // slow subscriber: drop rather than block producers
		}
	}
	return line
}

// Query returns matching lines ordered by seq.
func (s *LogStore) Query(project int64, q LogQuery) []domain.LogLine {
	limit := q.Limit
	if limit <= 0 {
		limit = DefaultLogLimit
	}
	if limit > MaxLogLimit {
		limit = MaxLogLimit
	}
	want := map[string]bool{}
	for _, svc := range q.Services {
		if svc != "" {
			want[svc] = true
		}
	}
	needle := strings.ToLower(q.Q)
	s.mu.RLock()
	var out []domain.LogLine
	for k, r := range s.buffers {
		if k.project != project || (len(want) > 0 && !want[k.service]) {
			continue
		}
		r.each(func(l domain.LogLine) {
			if l.Seq <= q.Since {
				return
			}
			if q.Stream != "" && l.Stream != q.Stream {
				return
			}
			if needle != "" && !strings.Contains(strings.ToLower(l.Text), needle) {
				return
			}
			out = append(out, l)
		})
	}
	s.mu.RUnlock()
	sort.Slice(out, func(i, j int) bool { return out[i].Seq < out[j].Seq })
	if len(out) > limit {
		out = out[len(out)-limit:]
	}
	if out == nil {
		out = []domain.LogLine{}
	}
	return out
}

// Clear drops buffered lines for the given services (all if empty).
func (s *LogStore) Clear(project int64, services []string) {
	want := map[string]bool{}
	for _, svc := range services {
		if svc != "" {
			want[svc] = true
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for k := range s.buffers {
		if k.project == project && (len(want) == 0 || want[k.service]) {
			delete(s.buffers, k)
		}
	}
}

// Subscribe returns a channel receiving new lines for project (optionally
// filtered by service) and a cancel function that closes it.
func (s *LogStore) Subscribe(project int64, services []string, buffer int) (<-chan domain.LogLine, func()) {
	if buffer <= 0 {
		buffer = 256
	}
	sub := &logSub{project: project, services: map[string]bool{}, ch: make(chan domain.LogLine, buffer)}
	for _, svc := range services {
		if svc != "" {
			sub.services[svc] = true
		}
	}
	s.mu.Lock()
	id := s.nextSub
	s.nextSub++
	s.subs[id] = sub
	s.mu.Unlock()
	var once sync.Once
	return sub.ch, func() {
		once.Do(func() {
			s.mu.Lock()
			delete(s.subs, id)
			close(sub.ch)
			s.mu.Unlock()
		})
	}
}

// Dropped returns how many lines were dropped for slow subscribers.
func (s *LogStore) Dropped() int64 {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.dropped
}

// redactable returns the distinct strings to redact: every secret of
// len >= 4 plus, for multi-line secrets, each of their lines of len >= 4
// (output is split into lines before redaction).
func redactable(secrets []string) []string {
	var vals []string
	seen := map[string]bool{}
	add := func(s string) {
		if len(s) >= 4 && !seen[s] {
			seen[s] = true
			vals = append(vals, s)
		}
	}
	for _, s := range secrets {
		add(s)
		if strings.ContainsAny(s, "\r\n") {
			for _, line := range strings.Split(s, "\n") {
				add(strings.TrimRight(line, "\r"))
			}
		}
	}
	return vals
}

// newRedactor returns a function replacing every secret (len >= 4), and
// every line of a multi-line secret, with ******.
func newRedactor(secrets []string) func(string) string {
	vals := redactable(secrets)
	if len(vals) == 0 {
		return func(s string) string { return s }
	}
	sort.Slice(vals, func(i, j int) bool { return len(vals[i]) > len(vals[j]) })
	pairs := make([]string, 0, 2*len(vals))
	for _, v := range vals {
		pairs = append(pairs, v, "******")
	}
	r := strings.NewReplacer(pairs...)
	return r.Replace
}

// safeCut returns a split point <= len(buf)-keep such that no complete
// occurrence of a secret straddles it. Any incomplete secret at the end of
// buf lies within the last keep bytes, so it stays in the carried-over tail.
func safeCut(buf string, vals []string, keep int) int {
	cut := len(buf) - keep
	if cut < 0 {
		return 0
	}
	for changed := true; changed; {
		changed = false
		for _, v := range vals {
			from := cut - len(v) + 1
			if from < 0 {
				from = 0
			}
			if i := strings.Index(buf[from:], v); i >= 0 && from+i < cut && from+i+len(v) > cut {
				cut = from + i
				changed = true
			}
		}
	}
	return cut
}
