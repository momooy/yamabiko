// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package yamabiko

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/AFK-in-RL/tsubasa/conf"
)

// What making yamabiko a service takes on every system that has it as one.

// quitRunning stops the yamabiko that runs with this configuration by
// itself, if one does, and waits for its adapter to be free.
func quitRunning(doc *conf.Doc, config string) error {
	addr := controlOf(doc)
	if addr == "" {
		return nil
	}
	client := overControl(addr, config)
	resp, err := client.Post("http://localhost/quit", "", nil)
	if err != nil {
		return nil // none answers
	}
	resp.Body.Close()
	for range 150 {
		time.Sleep(200 * time.Millisecond)
		if resp, err := client.Get("http://localhost/status"); err != nil {
			time.Sleep(time.Second) // the control plane goes before the adapter does
			return nil
		} else {
			resp.Body.Close()
		}
	}
	return errors.New("the yamabiko that runs now does not stop")
}

// bringConfig puts the configuration at from, read as doc, into data, with
// the lists it names by files beside it and the copies of those it names by
// address.
func bringConfig(from string, doc *conf.Doc, data string) error {
	beside := filepath.Dir(from)
	var files []string
	for _, line := range doc.Strs("route.rules") {
		kind, rest, _ := strings.Cut(line, ",")
		value, _, _ := strings.Cut(rest, ",")
		if value = filepath.Clean(strings.TrimSpace(value)); strings.EqualFold(strings.TrimSpace(kind), "list") && filepath.IsLocal(value) {
			files = append(files, value)
		}
	}
	_ = filepath.WalkDir(filepath.Join(beside, "fetched"), func(path string, d fs.DirEntry, err error) error {
		if rel, rerr := filepath.Rel(beside, path); err == nil && rerr == nil && d.Type().IsRegular() {
			files = append(files, rel)
		}
		return nil
	})
	slices.Sort(files)
	for _, name := range slices.Compact(files) {
		if strings.Contains(name, ":") { // an address, which has no file
			continue
		}
		to := filepath.Join(data, name)
		if err := os.MkdirAll(filepath.Dir(to), 0o700); err != nil {
			return err
		}
		if err := copyOver(filepath.Join(beside, name), to, 0o600); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	return copyOver(from, filepath.Join(data, "yamabiko.toml"), 0o600)
}

// copyOver makes to a copy of from, all of it or nothing. A file that is the
// same already is left alone: a driver that is loaded cannot be replaced.
func copyOver(from, to string, perm fs.FileMode) error {
	b, err := os.ReadFile(from)
	if err != nil {
		return err
	}
	if was, err := os.ReadFile(to); err == nil && bytes.Equal(was, b) {
		return nil
	}
	return conf.Replace(to, b, perm)
}
