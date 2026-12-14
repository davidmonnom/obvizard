package gitrepo

import (
	"bytes"
	"io"
	"regexp"
	"strconv"
	"strings"
)

// progressLine is how git fetch --progress reports a phase, such as
// "Receiving objects:  45% (1200/2650), 3.10 MiB | 1.20 MiB/s".
var progressLine = regexp.MustCompile(`^(?:remote: )?(Counting objects|Compressing objects|Receiving objects|Resolving deltas|Updating files): +([0-9]+)%(.*)$`)

// progressWriter turns Git's progress output, a line rewritten with carriage
// returns, into a message every 10 percent of each phase.
type progressWriter struct {
	report  func(string)
	pending []byte
	phase   string
	percent int
}

func newProgressWriter(report func(string)) *progressWriter {
	return &progressWriter{report: report, percent: -1}
}

func (w *progressWriter) Write(p []byte) (int, error) {
	w.pending = append(w.pending, p...)
	for {
		end := bytes.IndexAny(w.pending, "\r\n")
		if end < 0 {
			break
		}
		w.line(string(w.pending[:end]))
		w.pending = w.pending[end+1:]
	}
	// A line without an end is not progress worth keeping.
	if len(w.pending) > 4096 {
		w.pending = w.pending[:0]
	}
	return len(p), nil
}

func (w *progressWriter) line(line string) {
	match := progressLine.FindStringSubmatch(strings.TrimSpace(line))
	if match == nil {
		return
	}
	phase := match[1]
	percent, err := strconv.Atoi(match[2])
	if err != nil {
		return
	}
	if phase == w.phase && percent/10 == w.percent/10 && percent != 100 {
		return
	}
	if phase == w.phase && percent == w.percent {
		return
	}
	w.phase, w.percent = phase, percent
	message := phase + " " + match[2] + "%"
	// Receiving says how much was downloaded, after the counts.
	if detail := strings.TrimSpace(match[3]); phase == "Receiving objects" {
		if _, size, ok := strings.Cut(detail, ", "); ok {
			message += " · " + strings.TrimSuffix(strings.TrimSpace(strings.Split(size, "|")[0]), ",")
		}
	}
	w.report(message)
}

// teeWriter keeps Git's error output while it reports progress.
type teeWriter struct {
	keep     *bytes.Buffer
	progress io.Writer
}

func (t *teeWriter) Write(p []byte) (int, error) {
	// Only the end matters for an error: progress can be long.
	if t.keep.Len() > 64<<10 {
		tail := append([]byte(nil), t.keep.Bytes()[t.keep.Len()-16<<10:]...)
		t.keep.Reset()
		t.keep.Write(tail)
	}
	t.keep.Write(p)
	return t.progress.Write(p)
}
