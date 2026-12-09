package storage

import (
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// The pool holds a single connection (see Open), so any code that borrows a second
// one while the first is still held waits forever instead of failing. That is not a
// hypothetical: resolving a cross-conversation reference to an agent-authored
// message issued a second query inside the row loop and wedged the whole service,
// including /api/v1/status.
//
// The two shapes that hold a connection are an open *sql.Rows and an open *sql.Tx.
// This test reads the package source and fails if either shape is used to reach the
// pool again.
var (
	rowsLoop = regexp.MustCompile(`for\s+\w+\.Next\(\)\s*\{`)
	txOpen   = regexp.MustCompile(`(?:tx, err :?= s\.db\.BeginTx|tx, err := s\.db\.BeginTx)`)
	// A second borrow from the pool, not a use of the tx it already has.
	poolUse = regexp.MustCompile(`\bs\.db\.(QueryRowContext|QueryContext|ExecContext|BeginTx|PrepareContext)\b`)
)

func TestPoolIsNeverBorrowedTwice(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	// A guard on the guard: if the glob stops matching, this test would pass without
	// reading anything.
	if len(files) < 10 {
		t.Fatalf("only %d source files matched; the scan is not reading the package", len(files))
	}

	var offences []string
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		source, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		lines := strings.Split(string(source), "\n")
		for i, line := range lines {
			switch {
			case rowsLoop.MatchString(line):
				// Everything inside the loop body runs while the rows are open.
				for j, body := range blockAfter(lines, i) {
					if poolUse.MatchString(body) {
						offences = append(offences, filepath.Join(name, strconv.Itoa(i+j+1), strings.TrimSpace(body)))
					}
				}
			case txOpen.MatchString(line):
				// Everything up to the commit runs while the tx holds the connection.
				for j, body := range blockAfter(lines, i) {
					if poolUse.MatchString(body) {
						offences = append(offences, filepath.Join(name, strconv.Itoa(i+j+1), strings.TrimSpace(body)))
					}
				}
			}
		}
	}
	if len(offences) > 0 {
		t.Fatalf("the single-connection pool is borrowed while already held, which deadlocks:\n%s", strings.Join(offences, "\n"))
	}
}

// blockAfter returns the lines of the braced block that opens on the given line, up
// to and including its closing brace.
func blockAfter(lines []string, start int) []string {
	depth := 0
	var body []string
	for j := start; j < len(lines); j++ {
		depth += strings.Count(lines[j], "{") - strings.Count(lines[j], "}")
		if j > start {
			body = append(body, lines[j])
		}
		if j > start && depth <= 0 {
			return body
		}
	}
	return body
}
