package process

import (
	"fmt"
	"testing"
	"time"

	"github.com/devtakeoff/devtakeoff/internal/domain"
)

func TestRingBufferKeepsNewest(t *testing.T) {
	s := NewLogStore(3)
	for i := 1; i <= 5; i++ {
		s.Append(1, "api", domain.StreamStdout, fmt.Sprintf("line %d", i))
	}
	got := s.Query(1, LogQuery{})
	if len(got) != 3 || got[0].Text != "line 3" || got[2].Text != "line 5" {
		t.Fatalf("got %+v", got)
	}
	if got[0].Seq != 3 || got[2].Seq != 5 {
		t.Fatalf("seq not monotonic: %+v", got)
	}
}

func TestQueryFilters(t *testing.T) {
	s := NewLogStore(100)
	s.Append(1, "api", domain.StreamStdout, "GET /health 200")
	s.Append(1, "worker", domain.StreamStderr, "ERROR connecting to Kafka")
	s.Append(1, "api", domain.StreamStderr, "error: boom")
	s.Append(2, "api", domain.StreamStdout, "other project")
	s.Append(1, "api", domain.StreamSystem, "running (pid 1)")

	tests := []struct {
		name string
		q    LogQuery
		want []int64
	}{
		{"all of project", LogQuery{}, []int64{1, 2, 3, 5}},
		{"service", LogQuery{Services: []string{"api"}}, []int64{1, 3, 5}},
		{"multiple services", LogQuery{Services: []string{"api", "worker"}}, []int64{1, 2, 3, 5}},
		{"stream", LogQuery{Stream: domain.StreamStderr}, []int64{2, 3}},
		{"search case-insensitive", LogQuery{Q: "error"}, []int64{2, 3}},
		{"since", LogQuery{Since: 2}, []int64{3, 5}},
		{"limit keeps newest", LogQuery{Limit: 2}, []int64{3, 5}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := s.Query(1, tt.q)
			var seqs []int64
			for _, l := range got {
				seqs = append(seqs, l.Seq)
			}
			if fmt.Sprint(seqs) != fmt.Sprint(tt.want) {
				t.Fatalf("got %v want %v", seqs, tt.want)
			}
		})
	}
	s.Clear(1, []string{"api"})
	if got := s.Query(1, LogQuery{}); len(got) != 1 || got[0].Service != "worker" {
		t.Fatalf("after clear: %+v", got)
	}
}

func TestSubscribeFanOutAndSlowSubscriber(t *testing.T) {
	s := NewLogStore(100)
	fast, cancelFast := s.Subscribe(1, []string{"api"}, 10)
	defer cancelFast()
	slow, cancelSlow := s.Subscribe(1, nil, 1) // never drained
	defer cancelSlow()

	done := make(chan struct{})
	go func() {
		for i := 0; i < 5; i++ {
			s.Append(1, "api", domain.StreamStdout, fmt.Sprint(i))
			s.Append(1, "db", domain.StreamStdout, "ignored by fast")
		}
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("producer blocked by slow subscriber")
	}
	for i := 0; i < 5; i++ {
		l := <-fast
		if l.Service != "api" || l.Text != fmt.Sprint(i) {
			t.Fatalf("unexpected %+v", l)
		}
	}
	if len(slow) != 1 || s.Dropped() == 0 {
		t.Fatalf("expected drops for slow subscriber, len=%d dropped=%d", len(slow), s.Dropped())
	}
	cancelFast()
	cancelFast() // idempotent
	if _, ok := <-fast; ok {
		t.Fatal("channel should be closed")
	}
}

func TestRedactor(t *testing.T) {
	r := newRedactor([]string{"abc", "supersecret", "supersecret-long", ""})
	got := r("pw=supersecret-long other=supersecret short=abc")
	want := "pw=****** other=****** short=abc"
	if got != want {
		t.Fatalf("got %q want %q", got, want)
	}
	if newRedactor(nil)("x") != "x" {
		t.Fatal("nil redactor must be identity")
	}
}
