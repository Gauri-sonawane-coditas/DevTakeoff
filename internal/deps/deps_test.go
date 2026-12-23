package deps

import (
	"context"
	"errors"
	"net"
	"reflect"
	"testing"
	"time"
)

func TestTopoSort(t *testing.T) {
	tests := []struct {
		name  string
		nodes []string
		edges map[string][]string
		want  []string
	}{
		{"empty", nil, nil, []string{}},
		{"independent sorted", []string{"c", "a", "b"}, nil, []string{"a", "b", "c"}},
		{"chain", []string{"gateway", "orders", "db"}, map[string][]string{"gateway": {"orders"}, "orders": {"db"}}, []string{"db", "orders", "gateway"}},
		{"diamond", []string{"a", "b", "c", "d"}, map[string][]string{"a": {"b", "c"}, "b": {"d"}, "c": {"d"}}, []string{"d", "b", "c", "a"}},
		{"external deps ignored", []string{"api"}, map[string][]string{"api": {"postgres"}}, []string{"api"}},
		{"duplicate edges", []string{"a", "b"}, map[string][]string{"a": {"b", "b"}}, []string{"b", "a"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := TopoSort(tt.nodes, tt.edges)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("got %v want %v", got, tt.want)
			}
		})
	}
}

func TestTopoSortCycle(t *testing.T) {
	tests := []struct {
		name  string
		nodes []string
		edges map[string][]string
		want  []string
	}{
		{"self", []string{"a"}, map[string][]string{"a": {"a"}}, []string{"a", "a"}},
		{"three", []string{"a", "b", "c", "d"}, map[string][]string{"a": {"b"}, "b": {"c"}, "c": {"a"}, "d": nil}, []string{"a", "b", "c", "a"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := TopoSort(tt.nodes, tt.edges)
			if !errors.Is(err, ErrCycle) {
				t.Fatalf("err = %v", err)
			}
			var ce *CycleError
			if !errors.As(err, &ce) || !reflect.DeepEqual(ce.Cycle, tt.want) {
				t.Fatalf("cycle = %v want %v", ce, tt.want)
			}
		})
	}
}

func TestClosure(t *testing.T) {
	edges := map[string][]string{"gw": {"orders", "postgres"}, "orders": {"db"}, "db": nil, "x": nil}
	known := map[string]bool{"gw": true, "orders": true, "db": true, "x": true}
	got := Closure([]string{"gw"}, edges, known)
	if !reflect.DeepEqual(got, []string{"db", "gw", "orders"}) {
		t.Fatal(got)
	}
}

func TestFindPortConflicts(t *testing.T) {
	got := FindPortConflicts([]PortClaim{{"a", 8080}, {"b", 8081}, {"c", 8080}, {"d", 0}, {"e", 0}})
	want := []PortConflict{{Port: 8080, Owners: []string{"a", "c"}}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v", got)
	}
}

func TestPortInUseAndProbe(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	if !PortInUse(port) {
		t.Fatal("expected port in use")
	}
	if err := ProbeTCP(context.Background(), "127.0.0.1", port, time.Second); err != nil {
		t.Fatalf("probe: %v", err)
	}
	ln.Close()
	if PortInUse(port) {
		t.Fatal("expected port free after close")
	}
	if err := ProbeTCP(context.Background(), "127.0.0.1", port, 200*time.Millisecond); err == nil {
		t.Fatal("expected probe failure")
	}
	if err := ProbeTCP(context.Background(), "127.0.0.1", 0, time.Second); err == nil {
		t.Fatal("expected invalid port error")
	}
}
