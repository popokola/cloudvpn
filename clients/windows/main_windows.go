package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Microsoft/go-winio"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"
	"golang.zx2c4.com/wireguard/windows/conf"
	"golang.zx2c4.com/wireguard/windows/driver"
	"golang.zx2c4.com/wireguard/windows/tunnel"
)

const (
	broker      = "CloudVPNControl"
	adapter     = "CloudVPN"
	serviceName = "WireGuardTunnel$CloudVPN"
	pipe        = `\\.\pipe\CloudVPNControl`
)

func main() {
	if len(os.Args) != 2 || run(os.Args[1]) != nil {
		os.Exit(1)
	}
}
func run(mode string) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	conf.PresetRootDirectory(filepath.Dir(exe))
	switch mode {
	case "client":
		return relay()
	case "control":
		return svc.Run(broker, controller{})
	case "tunnel":
		tunnel.UseFixedGUIDInsteadOfDeterministic = true
		path, err := (&conf.Config{Name: adapter}).Path()
		if err != nil {
			return err
		}
		return tunnel.Run(path)
	case "install", "remove":
		m, err := mgr.Connect()
		if err != nil {
			return err
		}
		defer m.Disconnect()
		if mode == "remove" {
			for _, name := range []string{broker, serviceName} {
				s, err := m.OpenService(name)
				if errors.Is(err, windows.ERROR_SERVICE_DOES_NOT_EXIST) {
					continue
				}
				if err != nil {
					return err
				}
				defer s.Close()
				if err = stop(s); err != nil {
					return err
				}
				if err = s.Delete(); err != nil {
					return err
				}
			}
			conf.DeleteName(adapter)
			return nil
		}
		s, err := m.CreateService(serviceName, exe, mgr.Config{StartType: mgr.StartManual, Dependencies: []string{"Nsi", "TcpIp"}, SidType: windows.SERVICE_SID_TYPE_UNRESTRICTED}, "tunnel")
		if err != nil {
			return err
		}
		defer s.Close()
		b, err := m.CreateService(broker, exe, mgr.Config{StartType: mgr.StartAutomatic}, "control")
		if err != nil {
			s.Delete()
			return err
		}
		defer b.Close()
		if err = b.Start(); err != nil {
			b.Delete()
			s.Delete()
			return err
		}
		return nil
	}
	return errors.New("unknown mode")
}

// Authenticate the server against SCM before forwarding any private key.
func relay() error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c, err := winio.DialPipeAccess(ctx, pipe, 0x12019b)
	if err != nil {
		return err
	}
	defer c.Close()
	var pid uint32
	if err = windows.GetNamedPipeServerProcessId(windows.Handle(c.(interface{ Fd() uintptr }).Fd()), &pid); err != nil {
		return err
	}
	scm, err := windows.OpenSCManager(nil, nil, windows.SC_MANAGER_CONNECT)
	if err != nil {
		return err
	}
	defer windows.CloseServiceHandle(scm)
	handle, err := windows.OpenService(scm, windows.StringToUTF16Ptr(broker), windows.SERVICE_QUERY_STATUS)
	if err != nil {
		return err
	}
	s := mgr.Service{Handle: handle}
	defer s.Close()
	state, err := s.Query()
	if err != nil || pid == 0 || state.ProcessId != pid {
		return errors.New("invalid server")
	}
	go func() { io.Copy(c, os.Stdin); c.Close() }()
	_, err = io.Copy(os.Stdout, c)
	return err
}

type controller struct{}

func (controller) Execute(_ []string, requests <-chan svc.ChangeRequest, changes chan<- svc.Status) (bool, uint32) {
	changes <- svc.Status{State: svc.StartPending}
	m, err := mgr.Connect()
	if err != nil {
		return false, 1
	}
	defer m.Disconnect()
	s, err := m.OpenService(serviceName)
	if err != nil {
		return false, 2
	}
	defer s.Close()
	if stop(s) != nil {
		return false, 3
	}
	conf.DeleteName(adapter)
	// Local interactive users only. Exclude FILE_CREATE_PIPE_INSTANCE.
	l, err := winio.ListenPipe(pipe, &winio.PipeConfig{SecurityDescriptor: "D:P(D;;GA;;;NU)(A;;GA;;;SY)(A;;0x12019b;;;IU)"})
	if err != nil {
		return false, 4
	}
	defer l.Close()
	state := svc.Status{State: svc.Running, Accepts: svc.AcceptStop | svc.AcceptShutdown}
	changes <- state
	done := make(chan struct{})
	go func() {
		for req := range requests {
			if req.Cmd == svc.Stop || req.Cmd == svc.Shutdown {
				changes <- svc.Status{State: svc.StopPending}
				close(done)
				l.Close()
				return
			}
			changes <- state
		}
	}()
	for {
		c, err := l.Accept()
		if err != nil {
			return false, 0
		}
		if trustedClient(c) {
			serve(c, s, done)
		} else {
			c.Close()
		}
	}
}

// Limit control to the installed relay in the active console session.
func trustedClient(c net.Conn) bool {
	var pid, session uint32
	if windows.GetNamedPipeClientProcessId(windows.Handle(c.(interface{ Fd() uintptr }).Fd()), &pid) != nil ||
		windows.ProcessIdToSessionId(pid, &session) != nil || session != windows.WTSGetActiveConsoleSessionId() {
		return false
	}
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return false
	}
	defer windows.CloseHandle(h)
	path := make([]uint16, 32768)
	size := uint32(len(path))
	exe, err := os.Executable()
	return err == nil && windows.QueryFullProcessImageName(h, 0, &path[0], &size) == nil && strings.EqualFold(exe, windows.UTF16ToString(path[:size]))
}

func stop(s *mgr.Service) error {
	for i := 0; i < 100; i++ {
		st, err := s.Query()
		if err != nil {
			return err
		}
		switch st.State {
		case svc.Stopped:
			return nil
		case svc.Running:
			if _, err = s.Control(svc.Stop); err != nil {
				return err
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
	return errors.New("stop timeout")
}

type counters struct {
	Received uint64 `json:"received"`
	Sent     uint64 `json:"sent"`
}

func traffic() *counters {
	a, err := driver.OpenAdapter(adapter)
	if err != nil {
		return nil
	}
	defer a.Close()
	cfg, err := a.Configuration()
	if err != nil || cfg.PeerCount != 1 {
		return nil
	}
	peer := cfg.FirstPeer()
	if !recentHandshake(peer.LastHandshake, time.Now()) {
		return nil
	}
	return &counters{Received: peer.RxBytes, Sent: peer.TxBytes}
}

type request struct {
	Action, Configuration string
	Expires               int64
}
type response struct {
	Traffic *counters `json:"traffic,omitempty"`
	Status  string    `json:"status"`
	Error   string    `json:"error,omitempty"`
}

func serve(c net.Conn, s *mgr.Service, done <-chan struct{}) {
	defer c.Close()
	defer conf.DeleteName(adapter)
	defer stop(s)
	messages := make(chan request)
	closed := make(chan struct{})
	defer close(closed)
	go func() {
		defer close(messages)
		scanner := bufio.NewScanner(c)
		for scanner.Scan() {
			var r request
			if json.Unmarshal(scanner.Bytes(), &r) != nil {
				return
			}
			select {
			case messages <- r:
			case <-closed:
				return
			}
		}
	}()
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	var expiry, started time.Time
	write := func(r response) bool {
		c.SetWriteDeadline(time.Now().Add(2 * time.Second))
		return json.NewEncoder(c).Encode(r) == nil
	}
	send := func(status, msg string) bool { return write(response{Status: status, Error: msg}) }
	for {
		select {
		case <-done:
			return
		case r, ok := <-messages:
			if !ok {
				return
			}
			if r.Action == "connect" {
				exp := time.UnixMilli(r.Expires)
				if !validProfile(r.Configuration) || !exp.After(time.Now()) {
					send("error", "Profil invalide ou expiré.")
					continue
				}
				cfg, err := conf.FromWgQuick(r.Configuration, adapter)
				if err != nil {
					send("error", "Profil WireGuard invalide.")
					continue
				}
				if stop(s) != nil {
					return
				}
				expiry = time.Time{}
				if !exp.After(time.Now()) {
					conf.DeleteName(adapter)
					send("disconnected", "Profil expiré.")
					continue
				}
				if cfg.Save(true) != nil || s.Start() != nil {
					conf.DeleteName(adapter)
					send("disconnected", "Démarrage du tunnel impossible.")
					continue
				}
				expiry, started = exp, time.Now()
				if !send("connecting", "") {
					return
				}
			} else if r.Action == "disconnect" {
				if stop(s) != nil {
					return
				}
				conf.DeleteName(adapter)
				expiry = time.Time{}
				if !send("disconnected", "") {
					return
				}
			} else {
				return
			}
		case <-ticker.C:
			if expiry.IsZero() {
				continue
			}
			state, err := s.Query()
			var usage *counters
			if err == nil && state.State == svc.Running {
				usage = traffic()
			}
			switch {
			case time.Now().After(expiry):
				if stop(s) != nil {
					return
				}
				send("disconnected", "Profil expiré.")
				return
			case err != nil || state.State == svc.Stopped:
				send("disconnected", "Le tunnel Windows s’est arrêté.")
				return
			case usage != nil:
				status := "traffic"
				if !started.IsZero() {
					status = "connected"
					started = time.Time{}
				}
				if !write(response{Status: status, Traffic: usage}) {
					return
				}
			case started.IsZero() || time.Since(started) > 30*time.Second:
				if stop(s) != nil {
					return
				}
				send("disconnected", "Le serveur VPN ne répond pas.")
				return
			}
		}
	}
}
