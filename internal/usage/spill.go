package usage

import (
	"bufio"
	"encoding/json/v2"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"time"
)

// spill holds events Postgres couldn't take, one JSON line each, a file per
// day under dir. Synced per batch: an event that made it here survives a
// crash.
type spill struct {
	dir string
}

func (s spill) append(events []Event, now time.Time) error {
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return err
	}
	path := filepath.Join(s.dir, "usage-"+now.UTC().Format("2006-01-02")+".jsonl")
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	w := bufio.NewWriter(f)
	for _, e := range events {
		if err := json.MarshalWrite(w, e); err != nil {
			f.Close()
			return err
		}
		w.WriteByte('\n')
	}
	if err := errors.Join(w.Flush(), f.Sync()); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

// replay inserts every spilled file, oldest first, deleting each only once
// all of it is in. A failure leaves the file for next time; inserts are
// idempotent on id, so going over a half-inserted file again is safe.
func (s spill) replay(insert func([]Event) error, batch int) (replayed int, err error) {
	files, _ := filepath.Glob(filepath.Join(s.dir, "usage-*.jsonl"))
	sort.Strings(files)
	for _, path := range files {
		events, err := readSpill(path)
		if err != nil {
			return replayed, err
		}
		for start := 0; start < len(events); start += batch {
			if err := insert(events[start:min(start+batch, len(events))]); err != nil {
				return replayed, err
			}
		}
		if err := os.Remove(path); err != nil {
			return replayed, err
		}
		replayed += len(events)
	}
	return replayed, nil
}

// readSpill reads one file. A torn last line (a crash mid-write) is
// skipped: the batch it belonged to was never acknowledged as spilled.
func readSpill(path string) ([]Event, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var events []Event
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	for sc.Scan() {
		var e Event
		if err := json.Unmarshal(sc.Bytes(), &e); err != nil {
			continue
		}
		events = append(events, e)
	}
	if err := sc.Err(); err != nil {
		return nil, fmt.Errorf("reading %s: %w", path, err)
	}
	return events, nil
}
