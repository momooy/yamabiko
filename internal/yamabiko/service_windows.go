// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package yamabiko

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"

	"github.com/AFK-in-RL/tsubasa/anew"
	"github.com/AFK-in-RL/tsubasa/conf"
)

// yamabiko as a service of Windows: started with the system, started again
// when it crashes, and started and stopped by its user without being asked
// for an administrator's rights each time.
//
// A service has the system's rights, so what it runs and what it reads has to
// be out of the reach of programs that have the user's alone. -install copies
// the programs to Program Files and the configuration to ProgramData, where
// administrators write and nobody else. The user it is installed for may read
// there, connect to its control socket -- which is how the panel drives it --
// and start and stop it.
var serviceName = "yamabiko" // another, for a trial beside the one that is in use: -ldflags -X

// programFiles are what is installed beside yamabiko.exe, if it is there.
var programFiles = []string{"wintun.dll", "WinDivert.dll", "WinDivert64.sys", "LICENSE", "NOTICE", "THIRD-PARTY-LICENSES.txt"}

func serviceHomes() (programs, data string, err error) {
	if programs, err = windows.KnownFolderPath(windows.FOLDERID_ProgramFiles, 0); err != nil {
		return "", "", err
	}
	if data, err = windows.KnownFolderPath(windows.FOLDERID_ProgramData, 0); err != nil {
		return "", "", err
	}
	return filepath.Join(programs, serviceName), filepath.Join(data, serviceName), nil
}

// serviceFlags adds the flags of the service, and returns what does as they say
// once they are read: true if there is nothing more to do.
func serviceFlags() func() bool {
	install := flag.Bool("install", false, "make yamabiko a service of this Windows, which starts with it, and start it: the programs are copied to Program Files, and the file -config names to ProgramData as its configuration (without -config it keeps the one it has). Needs an administrator's rights")
	uninstall := flag.Bool("uninstall", false, "take that service away, and its programs; its configuration stays in ProgramData")
	user := flag.String("for", "", "with -install: the user who may drive the service, start it and stop it (default: the one who runs this)")
	asService := flag.Bool("service", false, "what the installed service is run with")
	again := flag.Bool("again", false, "what the service is started again with")
	config := flag.Lookup("config")
	return func() bool {
		var err error
		switch {
		case *asService:
			runService(*user)
		case *again:
			err = withService(func(s *mgr.Service) error {
				if err := waitStopped(s); err != nil { // the one that started this is at its end
					return err
				}
				return s.Start(anew.Trial + "=" + os.Getenv(anew.Trial))
			})
		case *install:
			err = installService(config.Value.String(), *user)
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

// installService makes yamabiko a service for user (a name or a SID; "": who
// runs this), with the configuration at config, or the one it has already
// where that is "", and starts it. A service that is there is brought up to
// this build.
func installService(config, user string) error {
	sid, err := sidOf(user)
	if err != nil {
		return err
	}
	programs, data, err := serviceHomes()
	if err != nil {
		return err
	}
	if err := makeOwn(data, sid); err != nil {
		return err
	}
	if kept, err := openLogFile(filepath.Join(data, "yamabiko.log")); err == nil {
		log.SetOutput(logOutput(kept, os.Stderr)) // where the panel looks for what went wrong
	}
	to := filepath.Join(data, "yamabiko.toml")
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

	m, err := mgr.Connect()
	if err != nil {
		return fmt.Errorf("%w (this needs an administrator's rights)", err)
	}
	defer m.Disconnect()
	s, err := m.OpenService(serviceName)
	if err == nil {
		defer s.Close()
		if err := stopService(s); err != nil {
			return err
		}
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	installed := filepath.Join(programs, "yamabiko.exe")
	if err := os.MkdirAll(programs, 0o755); err != nil {
		return err
	}
	if err := copyOver(exe, installed, 0o600); err != nil {
		return err
	}
	for _, name := range programFiles {
		if err := copyOver(filepath.Join(filepath.Dir(exe), name), filepath.Join(programs, name), 0o600); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	if config != to {
		if err := bringConfig(config, doc, data); err != nil {
			return err
		}
		if err := quitRunning(doc, config); err != nil {
			return err
		}
	}

	c := mgr.Config{
		StartType: mgr.StartAutomatic, ErrorControl: mgr.ErrorNormal, Dependencies: []string{"Tcpip", "nsi"},
		DisplayName: "yamabiko", Description: "Carries this machine's traffic through a tsubasa tunnel. Set up and driven by the yamabiko panel.",
	}
	args := []string{"-service", "-for", sid.String()}
	if s == nil {
		if s, err = m.CreateService(serviceName, installed, c, args...); err != nil {
			return err
		}
		defer s.Close()
	} else {
		now, err := s.Config()
		if err != nil {
			return err
		}
		c.StartType, c.ServiceType, c.ServiceStartName = now.StartType, now.ServiceType, now.ServiceStartName // as its user has set it
		c.BinaryPathName = windows.ComposeCommandLine(append([]string{installed}, args...))
		if err := s.UpdateConfig(c); err != nil {
			return err
		}
	}
	restart := func(after time.Duration) mgr.RecoveryAction {
		return mgr.RecoveryAction{Type: mgr.ServiceRestart, Delay: after}
	}
	if err := s.SetRecoveryActions([]mgr.RecoveryAction{restart(time.Second), restart(5 * time.Second), restart(30 * time.Second)}, 3600); err != nil {
		return err
	}
	if err := secure(serviceName, windows.SE_SERVICE, serviceRights(sid)); err != nil {
		return err
	}
	if err := s.Start(); err != nil {
		return err
	}
	log.Printf("yamabiko: a service of this machine: the programs are in %s, the configuration in %s", programs, data)
	return nil
}

// uninstallService takes the service away, and its programs. Its
// configuration stays where it is.
func uninstallService() error {
	programs, data, err := serviceHomes()
	if err != nil {
		return err
	}
	m, err := mgr.Connect()
	if err != nil {
		return fmt.Errorf("%w (this needs an administrator's rights)", err)
	}
	defer m.Disconnect()
	if s, err := m.OpenService(serviceName); err == nil {
		defer s.Close()
		if err := stopService(s); err != nil {
			return err
		}
		if err := s.Delete(); err != nil {
			return err
		}
	} else if !errors.Is(err, windows.ERROR_SERVICE_DOES_NOT_EXIST) {
		return err
	}
	log.Printf("yamabiko: the service is taken away; its configuration stays in %s", data)
	if err := os.RemoveAll(programs); err != nil {
		// This program, or a driver that is loaded: gone at the next start.
		_ = filepath.WalkDir(programs, func(path string, _ fs.DirEntry, _ error) error {
			if p, err := windows.UTF16PtrFromString(path); err == nil {
				_ = windows.MoveFileEx(p, nil, windows.MOVEFILE_DELAY_UNTIL_REBOOT)
			}
			return nil
		})
	}
	return nil
}

// stopService stops s, if it runs, and waits for it to be gone.
func stopService(s *mgr.Service) error {
	st, err := s.Query()
	if err != nil {
		return err
	}
	if st.State != svc.Stopped {
		if _, err := s.Control(svc.Stop); err != nil && !errors.Is(err, windows.ERROR_SERVICE_NOT_ACTIVE) {
			return err
		}
	}
	return waitStopped(s)
}

func waitStopped(s *mgr.Service) error {
	for end := time.Now().Add(30 * time.Second); ; time.Sleep(100 * time.Millisecond) {
		if st, err := s.Query(); err != nil || st.State == svc.Stopped {
			return err
		}
		if time.Now().After(end) {
			return errors.New("the service does not stop")
		}
	}
}

func sidOf(user string) (*windows.SID, error) {
	if user == "" {
		u, err := windows.GetCurrentProcessToken().GetTokenUser()
		if err != nil {
			return nil, err
		}
		return u.User.Sid, nil
	}
	if sid, err := windows.StringToSid(user); err == nil {
		return sid, nil
	}
	sid, _, _, err := windows.LookupSID("", user)
	if err != nil {
		return nil, fmt.Errorf("the user %q: %w", user, err)
	}
	return sid, nil
}

// What the service's user may do with its files (read them), with its control
// socket (connect to it, which takes writing) and with the service itself
// (see how it is, start it and stop it). The system and administrators may do
// everything, and nobody else anything.
func fileRights(user *windows.SID) string {
	return "D:P(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)(A;OICI;GRGX;;;" + user.String() + ")"
}

func socketRights(user string) string {
	return "D:P(A;;FA;;;SY)(A;;FA;;;BA)(A;;GRGW;;;" + user + ")"
}

// giveToUser gives a socket to the user the service was installed for.
func giveToUser(path string) error {
	return secure(path, windows.SE_FILE_OBJECT, socketRights(serviceRun.user))
}

func serviceRights(user *windows.SID) string {
	const all = "CCDCLCSWRPWPDTLOCRSDRCWDWO"
	return "D:(A;;" + all + ";;;SY)(A;;" + all + ";;;BA)(A;;CCLCSWRPWPLOCRRC;;;" + user.String() + ")"
}

func secure(object string, kind windows.SE_OBJECT_TYPE, sddl string) error {
	sd, err := windows.SecurityDescriptorFromString(sddl)
	if err != nil {
		return err
	}
	dacl, _, err := sd.DACL()
	if err != nil {
		return err
	}
	what := windows.SECURITY_INFORMATION(windows.DACL_SECURITY_INFORMATION)
	if strings.HasPrefix(sddl, "D:P") {
		what |= windows.PROTECTED_DACL_SECURITY_INFORMATION
	}
	return windows.SetNamedSecurityInfo(object, kind, what, nil, nil, dacl, nil)
}

// makeOwn makes dir the service's: made with its rights, so that there is no
// moment without them. One that somebody made before is not trusted to be a
// plain directory, nor what is in it to be the service's: an administrator
// must own it, or it is moved out of the way.
func makeOwn(dir string, user *windows.SID) error {
	sd, err := windows.SecurityDescriptorFromString("O:BA" + fileRights(user))
	if err != nil {
		return err
	}
	if fi, err := os.Lstat(dir); err == nil {
		if owned := ownedByAdministrators(dir); !fi.IsDir() || !owned {
			if err := os.Rename(dir, fmt.Sprintf("%s.%d", dir, time.Now().Unix())); err != nil {
				return err
			}
		}
	}
	name, err := windows.UTF16PtrFromString(dir)
	if err != nil {
		return err
	}
	sa := &windows.SecurityAttributes{SecurityDescriptor: sd}
	sa.Length = uint32(unsafe.Sizeof(*sa))
	if err := windows.CreateDirectory(name, sa); err != nil && !errors.Is(err, windows.ERROR_ALREADY_EXISTS) {
		return err
	}
	return secure(dir, windows.SE_FILE_OBJECT, fileRights(user))
}

func ownedByAdministrators(path string) bool {
	sd, err := windows.GetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION)
	if err != nil {
		return false
	}
	owner, _, err := sd.Owner()
	return err == nil && (owner.IsWellKnown(windows.WinBuiltinAdministratorsSid) || owner.IsWellKnown(windows.WinLocalSystemSid))
}

// runService runs yamabiko as the service the system has started.
func runService(user string) {
	_, data, err := serviceHomes()
	if err != nil {
		log.Fatalf("yamabiko: %v", err)
	}
	if kept, err := openLogFile(filepath.Join(data, "yamabiko.log")); err == nil {
		log.SetOutput(logOutput(kept, io.Discard))
	}
	serviceRun.user = user
	serviceRun.auto.Store(serviceStartsItself())
	anew.Starts = func(program string, env []string) error { // the system alone starts a service, and once it has stopped
		cmd := exec.Command(program, "-again")
		cmd.Env = env
		return cmd.Start()
	}
	if err := svc.Run(serviceName, service{config: filepath.Join(data, "yamabiko.toml")}); err != nil {
		log.Fatalf("yamabiko: the service: %v", err)
	}
}

type service struct{ config string }

// Execute is the service from its start to its stop. A run that ends by
// itself was told to (POST /quit), and the service has stopped; one that
// fails ends the process, which the system takes for a crash and starts it
// again (SetRecoveryActions).
func (s service) Execute(args []string, told <-chan svc.ChangeRequest, say chan<- svc.Status) (bool, uint32) {
	for _, a := range args { // its user may start it too: nothing else is taken from there
		if until, is := strings.CutPrefix(a, anew.Trial+"="); is {
			_ = os.Setenv(anew.Trial, until)
		}
	}
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	untilStopped = func() (context.Context, context.CancelFunc) { return ctx, stop }
	ended := make(chan struct{})
	go func() {
		defer close(ended)
		lives(s.config, false)
	}()
	const takes = svc.AcceptStop | svc.AcceptShutdown
	say <- svc.Status{State: svc.Running, Accepts: takes}
	for {
		select {
		case <-ended:
			return false, 0
		case c := <-told:
			switch c.Cmd {
			case svc.Interrogate:
				say <- c.CurrentStatus
			case svc.Stop, svc.Shutdown:
				say <- svc.Status{State: svc.StopPending, WaitHint: 20000}
				stop()
				<-ended
				return false, 0
			}
		}
	}
}

// serviceStartsItself says whether the service starts with the system.
func serviceStartsItself() bool {
	auto := false
	_ = withService(func(s *mgr.Service) error {
		c, err := s.Config()
		auto = err == nil && c.StartType == mgr.StartAutomatic
		return err
	})
	return auto
}

// startWithSystem has the service start with the system, or only when asked.
// The service does this for its user, who may start it and not say what it is.
func startWithSystem(yes bool) error {
	err := withService(func(s *mgr.Service) error {
		c, err := s.Config()
		if err != nil {
			return err
		}
		if c.StartType = mgr.StartManual; yes {
			c.StartType = mgr.StartAutomatic
		}
		return s.UpdateConfig(c)
	})
	if err == nil {
		serviceRun.auto.Store(yes)
	}
	return err
}

func withService(do func(*mgr.Service) error) error {
	m, err := mgr.Connect()
	if err != nil {
		return err
	}
	defer m.Disconnect()
	s, err := m.OpenService(serviceName)
	if err != nil {
		return err
	}
	defer s.Close()
	return do(s)
}
