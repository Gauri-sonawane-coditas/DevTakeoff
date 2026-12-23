package process

import (
	"io"
	"strings"
	"sync"
	"testing"
)

func TestRedactorMultiLineSecret(t *testing.T) {
	key := "-----BEGIN KEY-----\r\nAAAABBBBCCCC\nDDDDEEEE\nxy\n-----END KEY-----"
	r := newRedactor([]string{key})
	// Output is split into lines before redaction: each line must be caught.
	for _, line := range []string{"AAAABBBBCCCC", "got DDDDEEEE here", "-----BEGIN KEY-----"} {
		if got := r(line); strings.Contains(got, "AAAABBBBCCCC") || strings.Contains(got, "DDDDEEEE") || strings.Contains(got, "BEGIN KEY") {
			t.Fatalf("line not redacted: %q -> %q", line, got)
		}
	}
	// Lines shorter than 4 bytes are not redacted (too noisy).
	if got := r("xy"); got != "xy" {
		t.Fatalf("short line changed: %q", got)
	}
}

func TestReadLinesJoinsLongLines(t *testing.T) {
	secret := "S3CRET-" + strings.Repeat("q", 20)
	secrets := redactable([]string{secret})
	redact := newRedactor([]string{secret})
	m := &Manager{logs: NewLogStore(1000)}
	k := key{project: 1, name: "svc"}

	// The secret straddles the 64 KiB bufio boundary.
	pad := strings.Repeat("a", maxLineBytes-10)
	// A line much longer than maxJoinedLine with a secret near each forced cut.
	huge := strings.Repeat("b", maxJoinedLine+3) + secret + strings.Repeat("c", maxJoinedLine) + secret
	input := pad + secret + "tail\nnext " + secret + "\n" + huge + "\n"

	pr, pw := io.Pipe()
	var wg sync.WaitGroup
	wg.Add(1)
	go m.readLines(&wg, pr, k, "stdout", redact, secrets)
	go func() {
		// Write in odd-sized chunks.
		for i := 0; i < len(input); i += 7001 {
			end := i + 7001
			if end > len(input) {
				end = len(input)
			}
			_, _ = pw.Write([]byte(input[i:end]))
		}
		_ = pw.Close()
	}()
	wg.Wait()

	lines := m.logs.Query(1, LogQuery{Limit: 1000})
	var all strings.Builder
	for _, l := range lines {
		if strings.Contains(l.Text, secret) || strings.Contains(l.Text, "S3CRET") {
			t.Fatalf("secret leaked in a log line of len %d", len(l.Text))
		}
		all.WriteString(l.Text)
	}
	if !strings.HasPrefix(lines[0].Text, pad+"******tail") {
		t.Fatalf("first line not joined/redacted: len=%d", len(lines[0].Text))
	}
	if lines[1].Text != "next ******" {
		t.Fatalf("second line = %q", lines[1].Text)
	}
	if n := strings.Count(all.String(), "******"); n != 4 {
		t.Fatalf("expected 4 redactions, got %d", n)
	}
}

func TestSafeCut(t *testing.T) {
	vals := []string{"SECRET"}
	buf := "aaaaSECRETbbbb"
	// cut would land inside SECRET (index 7) -> moved to its start (4).
	if got := safeCut(buf, vals, 7); got != 4 {
		t.Fatalf("safeCut = %d", got)
	}
	if got := safeCut("aaaaaaaaaaaa", vals, 5); got != 7 {
		t.Fatalf("safeCut plain = %d", got)
	}
}
