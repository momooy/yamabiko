// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package yamabiko

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/AFK-in-RL/tsubasa/conf"
)

// On Linux systemd runs the keeper (service_unix.go).
const (
	thisSystem     = "Linux"
	serviceName    = "yamabiko.service"
	serviceUnit    = "/etc/systemd/system/" + serviceName
	serviceProgram = "/usr/local/libexec/yamabiko"
	serviceData    = "/var/lib/yamabiko"
)

// mayBeService says what is in the way of a service, if anything is.
func mayBeService() error {
	if fi, err := os.Lstat("/run/systemd/system"); err != nil || !fi.IsDir() { // sd_booted(3)
		return errors.New("only systemd can run yamabiko as this service, and it does not run here: have what does run yamabiko -config FILE")
	}
	if is, err := os.ReadFile(serviceUnit); err == nil && !bytes.Contains(is, []byte(serviceProgram+" -service ")) {
		return fmt.Errorf("%s is there, and yamabiko did not make it: it would be written over. Take it away first (systemctl disable --now yamabiko, and remove the file)", serviceUnit)
	}
	return nil
}

func systemctl(args ...string) error {
	out, err := exec.Command("systemctl", args...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("systemctl %s: %w: %s", strings.Join(args, " "), err, bytes.TrimSpace(out))
	}
	return nil
}

// unload has systemd end the service, if it has it, and waits for it to be gone.
func unload() error {
	if _, err := os.Lstat(serviceUnit); errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return systemctl("stop", serviceName)
}

// load tells systemd of the service, which is u's, and has it run. The files that its user
// reads are his: he can have them say what he likes by the sockets as well.
func load(u *user.User) error {
	uid, err := strconv.Atoi(u.Uid)
	if err != nil {
		return err
	}
	for _, name := range []string{"yamabiko.toml", "yamabiko.log", "yamabiko.log.old"} {
		if err := os.Lchown(filepath.Join(serviceData, name), uid, -1); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	if _, err := os.Stat("/sys/fs/selinux/enforce"); err == nil { // SELinux goes by what a file was made as, and not by where it is
		if out, err := exec.Command("restorecon", "-RF", filepath.Dir(serviceProgram), serviceData).CombinedOutput(); err != nil {
			log.Printf("yamabiko: restorecon: %v: %s", err, bytes.TrimSpace(out))
		}
	}
	if err := conf.Replace(serviceUnit, unit(u.Uid), 0o644); err != nil {
		return err
	}
	if err := systemctl("daemon-reload"); err != nil {
		return err
	}
	return systemctl("enable", "--now", serviceName)
}

// forget has systemd know nothing of a service that does not run.
func forget() error {
	if _, err := os.Lstat(serviceUnit); errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err := systemctl("disable", serviceName); err != nil {
		return err
	}
	if err := os.Remove(serviceUnit); err != nil {
		return err
	}
	return systemctl("daemon-reload")
}

// unit is what systemd is told of the service (systemd.service(5)): it runs the keeper from
// the start of the system on, whatever becomes of it. At its end yamabiko is told by the keeper,
// and puts the routes back while there still is a network.
func unit(uid string) []byte {
	return []byte(`# yamabiko -install makes this, and yamabiko -uninstall takes it away.
[Unit]
Description=yamabiko
Documentation=https://github.com/AFK-in-RL/yamabiko
After=network.target
StartLimitIntervalSec=0

[Service]
Type=exec
ExecStart=` + serviceProgram + ` -service -for ` + uid + `
KillMode=mixed
Restart=always
RestartSec=1
LimitNOFILE=1048576

[Install]
WantedBy=multi-user.target
`)
}

// letRead has everybody find what is in the directory of the service, and read none of it (load).
func letRead(dir, _ string) error { return os.Chmod(dir, 0o755) }
