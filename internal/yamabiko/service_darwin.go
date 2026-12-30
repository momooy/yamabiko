// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package yamabiko

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"os/user"
	"strings"
	"time"

	"github.com/AFK-in-RL/tsubasa/conf"
)

// On a Mac launchd runs the keeper (service_unix.go).
const (
	thisSystem     = "Mac"
	serviceLabel   = "io.github.afk-in-rl.yamabiko.service"
	servicePlist   = "/Library/LaunchDaemons/" + serviceLabel + ".plist"
	serviceProgram = "/Library/PrivilegedHelperTools/yamabiko"
	serviceData    = "/Library/Application Support/yamabiko"
)

func mayBeService() error { return nil }

func launchctl(args ...string) error {
	out, err := exec.Command("/bin/launchctl", args...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("launchctl %s: %w: %s", strings.Join(args, " "), err, bytes.TrimSpace(out))
	}
	return nil
}

// unload has launchd end the service, if it has it, and waits for it to be gone.
func unload() error {
	loaded := func() bool { return launchctl("print", "system/"+serviceLabel) == nil }
	if !loaded() {
		return nil
	}
	err := launchctl("bootout", "system/"+serviceLabel) // which may say that it is still at it
	for range 300 {
		if !loaded() {
			return nil
		}
		time.Sleep(100 * time.Millisecond)
	}
	return fmt.Errorf("the service does not stop: %v", err)
}

// load tells launchd of the service, which is u's, and has it run.
func load(u *user.User) error {
	if err := conf.Replace(servicePlist, plist(u.Uid), 0o644); err != nil {
		return err
	}
	if err := launchctl("enable", "system/"+serviceLabel); err != nil { // where someone has turned it off
		return err
	}
	return launchctl("bootstrap", "system", servicePlist)
}

// forget has launchd know nothing of a service that does not run.
func forget() error {
	if err := os.Remove(servicePlist); !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

// plist is what launchd is told of the service (launchd.plist(5)): it runs the
// keeper from the start of the system on, whatever becomes of it, and keeps it
// from nothing that a program with a window may have.
func plist(uid string) []byte {
	var b bytes.Buffer
	b.WriteString(xml.Header + `<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>Label</key><string>` + serviceLabel + `</string>
	<key>ProgramArguments</key><array><string>` + serviceProgram + `</string><string>-service</string><string>-for</string><string>` + uid + `</string></array>
	<key>RunAtLoad</key><true/>
	<key>KeepAlive</key><true/>
	<key>ProcessType</key><string>Interactive</string>
</dict>
</plist>
`)
	return b.Bytes()
}

// letRead has its user, and nobody else, read what is in the directory of a
// service that does not run; what is made in it later has that from it.
func letRead(dir, name string) error {
	if err := dropSockets(dir); err != nil { // chmod fails on one, on some releases of macOS
		return err
	}
	may := "user:" + name + " allow list,search,readattr,readextattr,readsecurity,file_inherit,directory_inherit"
	for _, args := range [][]string{{"-R", "-N", dir}, {"-R", "+a", may, dir}} {
		if out, err := exec.Command("/bin/chmod", args...).CombinedOutput(); err != nil {
			return fmt.Errorf("the rights of %s: %w: %s", dir, err, bytes.TrimSpace(out))
		}
	}
	return nil
}
