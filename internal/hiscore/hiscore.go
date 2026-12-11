// Package hiscore keeps a game's high-score table between sessions, the
// way MAME's hiscore support does (and with its hiscore.dat entries): once
// the game has set up its default table after power-on (each region's
// first and last bytes hold their known values), the saved table is
// written over it, and from then on the table is saved whenever it
// changes. The file is shared by the standalone build and Arcade++.
//
// This file is the same in every MonroeWorld port; keep the copies in step.
package hiscore

import (
	"bytes"
	"os"
	"path/filepath"
)

// Region is part of the table: Len bytes of Mem from Off, whose first and
// last bytes are Start and End once the game has set it up.
type Region struct {
	Mem        []byte
	Off, Len   int
	Start, End byte
}

// Table is a game's high-score table.
type Table struct {
	game     string
	regions  []Region
	saved    []byte
	frames   int
	waited   int
	check    int
	restored bool
	disabled bool
}

// New returns the table for game, made of regions (MAME hiscore.dat order).
func New(game string, regions ...Region) *Table {
	t := &Table{game: game, regions: regions}
	if d, err := os.ReadFile(Path(game)); err == nil && len(d) == t.size() {
		t.saved = d
	}
	return t
}

// Path is the file the table is kept in.
func Path(game string) string {
	dir, err := os.UserConfigDir()
	if err != nil {
		dir = "."
	}
	return filepath.Join(dir, "monroeworld-arcadepp", "hiscores", game+".hi")
}

func (t *Table) size() int {
	n := 0
	for _, r := range t.regions {
		n += r.Len
	}
	return n
}

func (t *Table) read() []byte {
	var b []byte
	for _, r := range t.regions {
		b = append(b, r.Mem[r.Off:r.Off+r.Len]...)
	}
	return b
}

func (t *Table) put(d []byte) {
	k := 0
	for _, r := range t.regions {
		copy(r.Mem[r.Off:r.Off+r.Len], d[k:k+r.Len])
		k += r.Len
	}
}

// ready: every region shows the game's freshly set-up table.
func (t *Table) ready() bool {
	for _, r := range t.regions {
		if r.Mem[r.Off] != r.Start || r.Mem[r.Off+r.Len-1] != r.End {
			return false
		}
	}
	return true
}

// Frame runs once a frame, after the game's.
func (t *Table) Frame() {
	if t.disabled {
		return
	}
	t.frames++
	if !t.restored {
		// power-on memory can match by chance before the game has set the
		// table up: wait a few seconds, then for the match to hold
		if t.frames < 240 || !t.ready() {
			t.waited = 0
			return
		}
		if t.waited++; t.waited < 10 {
			return
		}
		t.restored = true
		if t.saved != nil {
			t.put(t.saved)
		} else {
			t.saved = t.read()
		}
		return
	}
	cur := t.read()
	if bytes.Equal(cur, t.saved) {
		t.check = 0
		return
	}
	// save once a change has held for a second (not mid-entry)
	if t.check++; t.check < 60 {
		return
	}
	t.check = 0
	t.saved = cur
	t.save()
}

func (t *Table) save() {
	p := Path(t.game)
	if os.MkdirAll(filepath.Dir(p), 0o755) != nil {
		return
	}
	tmp := p + ".tmp"
	if os.WriteFile(tmp, t.saved, 0o644) == nil {
		os.Rename(tmp, p)
	}
}

// Restored reports whether the saved table has gone in (or, with none
// saved, whether the game's own table has been taken as the start).
func (t *Table) Restored() bool { return t.restored }

// Snapshot is the table as it is in memory now.
func (t *Table) Snapshot() []byte { return t.read() }

// Game is the game's name (the file's).
func (t *Table) Game() string { return t.game }

// Disable stops restoring and saving.
func (t *Table) Disable() { t.disabled = true }

// Reset deletes the saved table for game (it's back to the game's own
// defaults from the next start).
func Reset(game string) error {
	err := os.Remove(Path(game))
	if os.IsNotExist(err) {
		return nil
	}
	return err
}
