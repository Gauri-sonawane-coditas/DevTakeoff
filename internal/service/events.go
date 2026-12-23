package service

import (
	"sync"

	"github.com/devtakeoff/devtakeoff/internal/domain"
	"github.com/devtakeoff/devtakeoff/internal/process"
)

// Event types sent over the project events stream.
const (
	EventAnalysisStale = "analysis-stale"
	EventStatus        = "status"
)

// Event is a server-sent event for a project. Data never contains values.
type Event struct {
	Type string
	Data any
}

type broker struct {
	mu   sync.Mutex
	subs map[int]brokerSub
	next int
}

type brokerSub struct {
	project int64
	ch      chan Event
}

func newBroker() *broker { return &broker{subs: map[int]brokerSub{}} }

func (b *broker) publish(project int64, ev Event) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, s := range b.subs {
		if s.project != project {
			continue
		}
		select {
		case s.ch <- ev:
		default:
		}
	}
}

func (b *broker) subscribe(project int64) (<-chan Event, func()) {
	ch := make(chan Event, 32)
	b.mu.Lock()
	id := b.next
	b.next++
	b.subs[id] = brokerSub{project: project, ch: ch}
	b.mu.Unlock()
	var once sync.Once
	return ch, func() {
		once.Do(func() {
			b.mu.Lock()
			delete(b.subs, id)
			close(ch)
			b.mu.Unlock()
		})
	}
}

// SubscribeEvents streams analysis-stale and service status events of a
// project. Call cancel when done.
func (s *Service) SubscribeEvents(projectID int64) (<-chan Event, func()) {
	out := make(chan Event, 64)
	stale, cancelStale := s.events.subscribe(projectID)
	status, cancelStatus := s.runner.SubscribeStatus(64)
	done := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			select {
			case <-done:
				return
			case ev, ok := <-stale:
				if !ok {
					return
				}
				select {
				case out <- ev:
				default:
				}
			case st, ok := <-status:
				if !ok {
					return
				}
				if st.ProjectID != projectID {
					continue
				}
				select {
				case out <- Event{Type: EventStatus, Data: st}:
				default:
				}
			}
		}
	}()
	var once sync.Once
	return out, func() {
		once.Do(func() {
			close(done)
			cancelStale()
			cancelStatus()
			wg.Wait()
			close(out)
		})
	}
}

// SubscribeLogs streams new log lines of a project (optionally filtered).
func (s *Service) SubscribeLogs(projectID int64, services []string) (<-chan domain.LogLine, func()) {
	return s.runner.Logs().Subscribe(projectID, services, 512)
}

// Logs queries buffered logs.
func (s *Service) Logs(projectID int64, q process.LogQuery) []domain.LogLine {
	return s.runner.Logs().Query(projectID, q)
}

// ClearLogs clears buffered logs.
func (s *Service) ClearLogs(projectID int64, services []string) {
	s.runner.Logs().Clear(projectID, services)
}

func (s *Service) markStale(projectID int64, path string) {
	ctx := s.bg
	if err := s.store.SetStale(ctx, projectID, true); err != nil {
		s.log.Warn("mark project stale", "project", projectID, "err", err)
		return
	}
	s.events.publish(projectID, Event{Type: EventAnalysisStale, Data: map[string]any{"projectId": projectID, "path": path}})
}
