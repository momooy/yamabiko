// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

//go:build darwin || linux

package yamabiko

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"os/user"
	"path/filepath"
	"runtime/debug"
	"strconv"
	"syscall"
	"time"

	"github.com/AFK-in-RL/tsubasa/conf"
)

// yamabiko as a service of a Mac, or of a Linux that systemd runs: the system
// starts it, before anyone signs in, and looks after it, and its user starts and
// stops it without being asked for an administrator's password each time.
//
// What the system runs all the time is the keeper; yamabiko is a process under
// it. It has root's rights, so what it runs and what it reads has to be out of
// the reach of programs that have the user's alone. -install copies yamabiko to
// where the system keeps such programs (serviceProgram) and the configuration to
// a directory of the service's own (serviceData). The user it is installed for
// may read there and connect to the sockets in it, which is how the panel drives
// it.
const keeperSocket = "keeper.sock"

// withSystemMark is a file: where it is, yamabiko starts with the system.
var withSystemMark = filepath.Join(serviceData, "starts-with-the-system")

// serviceFlags adds the flags of the service, and returns what does as they say
// once they are read: true if there is nothing more to do.
func serviceFlags() func() bool {
	install := flag.Bool("install", false, "make yamabiko a service of this "+thisSystem+", which starts with it, and start it: yamabiko is copied to "+filepath.Dir(serviceProgram)+", and the file -config names to "+serviceData+" as its configuration (without -config it keeps the one it has). Needs root's rights")
	byHand := flag.Bool("by-hand", false, "with -install -config: the service does not start with the "+thisSystem+", only when it is asked to")
	uninstall := flag.Bool("uninstall", false, "take that service away, and its program; its configuration stays in "+serviceData)
	whose := flag.String("for", "", "with -install: the user who may drive the service, start it and stop it, by name or number (default: the one who runs this by sudo)")
	asService := flag.Bool("service", false, "what the installed service is run with")
	kept := flag.Bool("kept", false, "what the service runs yamabiko with")
	config := flag.Lookup("config")
	return func() bool {
		var err error
		switch {
		case *asService:
			err = runKeeper(*whose)
		case *kept:
			runKept(*whose)
		case *install:
			err = installService(config.Value.String(), *whose, !*byHand)
		case *uninstall:
			err = uninstallService()
		default:
			return false
		}
		if err != nil {
			log.Fatalf("yamabiko: %v", err)
		}
		return true
	}
}

// installService makes yamabiko a service for whose (a user's name or number;
// "": who runs this by sudo), with the configuration at config, or the one it
// has already where that is "", and starts it. A service that is there is
// brought up to this build.
func installService(config, whose string, withSystem bool) error {
	if os.Geteuid() != 0 {
		return errors.New("a service is made with root's rights: run this by sudo")
	}
	if err := mayBeService(); err != nil {
		return err
	}
	u, err := userOf(whose)
	if err != nil {
		return err
	}
	if err := makeOwn(serviceData); err != nil {
		return err
	}
	if kept, err := openLogFile(filepath.Join(serviceData, "yamabiko.log")); err == nil {
		log.SetOutput(logOutput(kept, os.Stderr)) // where the panel looks for what went wrong
	}
	to := filepath.Join(serviceData, "yamabiko.toml")
	if config == "" {
		config = to
	}
	doc, err := conf.ParseFile(config)
	if err != nil {
		return err
	}
	if _, err := prepare(doc, false); err != nil {
		return err
	}

	if err := unload(); err != nil {
		return err
	}
	if err := letRead(serviceData, u.Username); err != nil {
		return err
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	dir := filepath.Dir(serviceProgram)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	if fi, err := os.Lstat(dir); err != nil {
		return err
	} else if !rootsAlone(fi) {
		return fmt.Errorf("%s is not root's alone: a program that anyone can replace is not run with root's rights", dir)
	}
	if err := copyOver(exe, serviceProgram, 0o755); err != nil {
		return err
	}
	if config != to {
		if err := bringConfig(config, doc, serviceData); err != nil {
			return err
		}
		if err := quitRunning(doc, config); err != nil {
			return err
		}
		if err := markWithSystem(withSystem); err != nil {
			return err
		}
	}
	if err := load(u); err != nil {
		return err
	}
	if err := askKeeper(); err != nil {
		return err
	}
	log.Printf("yamabiko: a service of this %s: it runs %s, with the configuration in %s", thisSystem, serviceProgram, serviceData)
	return nil
}

// uninstallService takes the service away, and its program. Its configuration
// stays where it is.
func uninstallService() error {
	if os.Geteuid() != 0 {
		return errors.New("a service is taken away with root's rights: run this by sudo")
	}
	if err := unload(); err != nil {
		return err
	}
	if err := forget(); err != nil {
		return err
	}
	for _, path := range []string{serviceProgram, withSystemMark} {
		if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	if err := dropSockets(serviceData); err != nil {
		return err
	}
	log.Printf("yamabiko: the service is taken away; its configuration stays in %s", serviceData)
	return nil
}

// userOf is the user of that name or number, or, where whose is "", the one who
// runs this by sudo.
func userOf(whose string) (*user.User, error) {
	if whose == "" {
		if whose = cmp.Or(os.Getenv("SUDO_UID"), os.Getenv("PKEXEC_UID")); whose == "" {
			return nil, errors.New("whose is the service? (-for USER)")
		}
	}
	if _, err := strconv.Atoi(whose); err == nil {
		return user.LookupId(whose)
	}
	return user.Lookup(whose)
}

// rootsAlone says that a file or a directory is root's, and that nobody else can
// put another in its place or into it.
func rootsAlone(fi fs.FileInfo) bool {
	st, ok := fi.Sys().(*syscall.Stat_t)
	return ok && st.Uid == 0 && fi.Mode().Perm()&0o022 == 0
}

// makeOwn makes dir the service's, and root's. One that somebody made
// before is not trusted to be a plain directory, nor what is in it to be the
// service's: it is root's alone, or it is moved out of the way.
func makeOwn(dir string) error {
	if fi, err := os.Lstat(dir); err == nil && (!fi.IsDir() || !rootsAlone(fi)) {
		if err := os.Rename(dir, fmt.Sprintf("%s.%d", dir, time.Now().Unix())); err != nil {
			return err
		}
	}
	if err := os.Mkdir(dir, 0o700); err != nil && !errors.Is(err, fs.ErrExist) {
		return err
	}
	return os.Chmod(dir, 0o700)
}

// dropSockets takes away the sockets in the directory of a service that does not run.
func dropSockets(dir string) error {
	in, err := os.ReadDir(dir)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	for _, e := range in {
		if e.Type()&fs.ModeSocket == 0 {
			continue
		}
		if err := os.Remove(filepath.Join(dir, e.Name())); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	return nil
}

// askKeeper has the keeper that was just started start yamabiko, if it has not.
func askKeeper() error {
	client := overControl("unix:"+keeperSocket, filepath.Join(serviceData, "yamabiko.toml"))
	for end := time.Now().Add(20 * time.Second); ; time.Sleep(100 * time.Millisecond) {
		resp, err := client.Post("http://localhost/start", "", nil)
		if err != nil {
			if time.Now().After(end) {
				return fmt.Errorf("the service does not answer: %w", err)
			}
			continue
		}
		said, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<10))
		resp.Body.Close()
		if resp.StatusCode == http.StatusNoContent || resp.StatusCode == http.StatusConflict {
			return nil
		}
		return fmt.Errorf("the service does not start yamabiko: %s", bytes.TrimSpace(said))
	}
}

// runKeeper is the keeper, as the system starts it.
func runKeeper(uid string) error {
	logTo := filepath.Join(serviceData, "yamabiko.log")
	log.SetOutput(appendTo(logTo))
	if f, err := os.OpenFile(logTo, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600); err == nil {
		_ = debug.SetCrashOutput(f, debug.CrashOptions{})
		f.Close()
	}
	serviceRun.user = uid
	ln, _, err := controlListen("unix:"+keeperSocket, filepath.Join(serviceData, "yamabiko.toml"))
	if err != nil {
		return err
	}
	defer ln.Close()
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	k := newKeeper(func() *exec.Cmd { return exec.Command(exe, "-kept", "-for", uid) })
	srv := &http.Server{Handler: k, ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 5 * time.Second, MaxHeaderBytes: 8 << 10}
	go srv.Serve(ln)
	k.keep(ctx, startsWithSystem())
	return nil
}

// runKept is yamabiko under the keeper.
func runKept(uid string) {
	if kept, err := openLogFile(filepath.Join(serviceData, "yamabiko.log")); err == nil {
		log.SetOutput(logOutput(kept, io.Discard))
	}
	serviceRun.user = uid
	serviceRun.auto.Store(startsWithSystem())
	lives(filepath.Join(serviceData, "yamabiko.toml"), false)
}

// giveToUser gives a socket to the user the service was installed for.
func giveToUser(path string) error {
	uid, err := strconv.Atoi(serviceRun.user)
	if err == nil {
		err = os.Chown(path, uid, -1)
	}
	if err == nil {
		err = os.Chmod(path, 0o600)
	}
	return err
}

func startsWithSystem() bool {
	_, err := os.Lstat(withSystemMark)
	return err == nil
}

func markWithSystem(yes bool) error {
	if yes {
		return os.WriteFile(withSystemMark, nil, 0o600)
	}
	if err := os.Remove(withSystemMark); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

// startWithSystem has yamabiko start with the system, or only when asked. The
// service does this for its user, who may not write there.
func startWithSystem(yes bool) error {
	err := markWithSystem(yes)
	if err == nil {
		serviceRun.auto.Store(yes)
	}
	return err
}
