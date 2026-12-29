// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package yamabiko

import (
	"bytes"
	"compress/gzip"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/AFK-in-RL/tsubasa/conf"
	"github.com/AFK-in-RL/yamabiko/internal/names"
)

// What the names desk's probes found, and the answers it keeps, are kept
// across restarts, so that a restart (to change settings, or of the machine)
// does not send every name back to waiting. It names the sites the user has visited,
// so it is kept encrypted: AES-256-GCM, under a key the operating system
// guards for this user alone (DPAPI on Windows; on Linux a file only root can
// read, as yamabiko runs as root there).

const cacheMagic = "YNC1" // the format of the file

type cacheFile struct {
	// Fingerprint is of what the probes' findings depend on: the resolvers
	// probed, the network asked for, and the addresses that go direct. A
	// cache made under others is not used.
	Fingerprint string       `json:"fingerprint"`
	Exits       string       `json:"exits"` // where the answers were asked from (exitsOf): of use from there alone
	Saved       time.Time    `json:"saved"`
	Memory      names.Memory `json:"memory"`
}

// cacheFingerprint is what a cache's findings depend on.
func cacheFingerprint(nc namesConfig, direct []string) string {
	h := sha256.New()
	fmt.Fprintf(h, "subnet %s\n", nc.Subnet)
	for _, a := range nc.Probe {
		fmt.Fprintf(h, "probe %s\n", a)
	}
	sorted := append([]string(nil), direct...)
	sort.Strings(sorted)
	for _, p := range sorted {
		fmt.Fprintf(h, "direct %s\n", p)
	}
	return hex.EncodeToString(h.Sum(nil))
}

// cachePaths are the cache file and its key for the adapter tun.
func cachePaths(tun string) (data, key string) {
	dir := cacheDir()
	base := "names-" + fileSafe(tun)
	return filepath.Join(dir, base+".cache"), filepath.Join(dir, base+".key")
}

// fileSafe is s with what a file name may not hold made underscores.
func fileSafe(s string) string {
	b := []byte(s)
	for i, c := range b {
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9', c == '-', c == '.':
		default:
			b[i] = '_'
		}
	}
	return string(b)
}

// cacheKey reads the key at path, made the first time. A key that cannot be
// read (another user's, or a damaged file) is replaced: the cache under it is
// lost, and nothing else.
func cacheKey(path string) ([]byte, error) {
	if sealed, err := os.ReadFile(path); err == nil {
		if key, err := unprotectKey(sealed); err == nil && len(key) == 32 {
			return key, nil
		}
	}
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		return nil, err
	}
	sealed, err := protectKey(key)
	if err != nil {
		return nil, err
	}
	if err := writePrivate(path, sealed); err != nil {
		return nil, err
	}
	return key, nil
}

// writePrivate writes data to path in one step, in a directory and a file only
// the owner can read where the system has such modes (Linux).
func writePrivate(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// sealCache compresses and encrypts plain under key: magic, nonce, sealed.
func sealCache(key, plain []byte) ([]byte, error) {
	var z bytes.Buffer
	zw := gzip.NewWriter(&z)
	if _, err := zw.Write(plain); err != nil {
		return nil, err
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	out := append([]byte(cacheMagic), nonce...)
	return gcm.Seal(out, nonce, z.Bytes(), []byte(cacheMagic)), nil
}

// openCache undoes sealCache; it fails for a file not sealed under key, or
// altered since.
func openCache(key, sealed []byte) ([]byte, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	head := len(cacheMagic) + gcm.NonceSize()
	if len(sealed) < head || string(sealed[:len(cacheMagic)]) != cacheMagic {
		return nil, errors.New("not a names cache")
	}
	z, err := gcm.Open(nil, sealed[len(cacheMagic):head], sealed[head:], []byte(cacheMagic))
	if err != nil {
		return nil, errors.New("the names cache does not open under this key")
	}
	zr, err := gzip.NewReader(bytes.NewReader(z))
	if err != nil {
		return nil, err
	}
	return io.ReadAll(io.LimitReader(zr, 64<<20))
}

// namesCache keeps a desk's findings in a file.
type namesCache struct {
	data, keyPath string
	mu            sync.Mutex // of the next, which another configuration changes
	fingerprint   string
	exits         atomic.Pointer[func() string] // cacheFile.Exits as it is now
	saved         uint64                        // what Remember said at the last save
}

// from says where the desk's answers are asked from.
func (c *namesCache) from(exits func() string) {
	if c != nil {
		c.exits.Store(&exits)
	}
}

// of says what the findings depend on from now on.
func (c *namesCache) of(fingerprint string) {
	if c != nil {
		c.mu.Lock()
		c.fingerprint = fingerprint
		c.mu.Unlock()
	}
}

func (c *namesCache) where() string {
	if exits := c.exits.Load(); exits != nil {
		return (*exits)()
	}
	return ""
}

// startExits is exitsOf as a run of d begins.
func startExits(d *conf.Doc, exits []string) string {
	lanes, _ := lanesFromDoc(d)
	at := map[string]string{}
	maps.Copy(at, lanes)
	if nodes, err := nodesFromDoc(d); err == nil && len(nodes) > 0 {
		n, _ := pickNode(nodes, configActive(d))
		exits = []string{n.Name}
	}
	if start := strings.TrimSpace(d.Str("active", "")); goesInside(start) {
		exits = []string{start}
	}
	if len(exits) > 0 {
		at[defaultLane] = exits[0]
	}
	return exitsOf(at)
}

// exitsOf says which exit each lane is set to, the default one's under "".
func exitsOf(lanes map[string]string) string {
	var out []string
	for lane, exit := range lanes {
		out = append(out, lane+"="+exit)
	}
	sort.Strings(out)
	return strings.Join(out, "\n")
}

// load gives the desk what the file holds, if it was made under the same
// fingerprint and opens under the key. It says how many entries it gave.
func (c *namesCache) load(desk *names.Desk) (int, error) {
	sealed, err := os.ReadFile(c.data)
	if errors.Is(err, os.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	key, err := cacheKey(c.keyPath)
	if err != nil {
		return 0, err
	}
	plain, err := openCache(key, sealed)
	if err != nil {
		return 0, err
	}
	var f cacheFile
	if err := json.Unmarshal(plain, &f); err != nil {
		return 0, err
	}
	if f.Fingerprint != c.fingerprint {
		return 0, errors.New("made under other probe settings or other direct networks; not used")
	}
	if f.Exits != c.where() {
		f.Memory.Answers = nil
	}
	n := desk.Recall(f.Memory)
	_, c.saved = desk.Remember()
	return n, nil
}

// save writes what the desk has found, if it has found anything since the
// last save, or if force.
func (c *namesCache) save(desk *names.Desk, force bool) error {
	m, learned := desk.Remember()
	if !force && learned == c.saved {
		return nil
	}
	c.mu.Lock()
	of := c.fingerprint
	c.mu.Unlock()
	plain, err := json.Marshal(cacheFile{Fingerprint: of, Exits: c.where(), Saved: time.Now().UTC(), Memory: m})
	if err != nil {
		return err
	}
	key, err := cacheKey(c.keyPath)
	if err != nil {
		return err
	}
	sealed, err := sealCache(key, plain)
	if err != nil {
		return err
	}
	if err := writePrivate(c.data, sealed); err != nil {
		return err
	}
	c.saved = learned
	return nil
}
