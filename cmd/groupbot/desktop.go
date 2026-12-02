package main

import (
	"errors"
	"log/slog"
	"net"
	"net/url"
	"os"
	"strings"

	"groupbot/internal/config"
)

// An existing deployment must pass normal serve validation. Initialize only
// a new or empty root so launching the desktop cannot repair partial state.
func desktop(root, remote string, open func(string) error) error {
	if remote != "" {
		u, err := url.Parse(remote)
		if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.Path != "" && u.Path != "/" || u.RawQuery != "" || u.ForceQuery || strings.Contains(remote, "#") {
			return errors.New("desktop --remote requires an HTTPS service origin")
		}
		return open(u.Scheme + "://" + u.Host + "/")
	}
	entries, err := os.ReadDir(root)
	if errors.Is(err, os.ErrNotExist) || err == nil && len(entries) == 0 {
		if err = config.InitDesktop(root); err != nil {
			return err
		}
	} else if err != nil {
		return err
	}
	return serve(root, func(addr *net.TCPAddr) {
		browserAddr := *addr
		if browserAddr.IP.IsUnspecified() {
			if browserAddr.IP.To4() != nil {
				browserAddr.IP = net.IPv4(127, 0, 0, 1)
			} else {
				browserAddr.IP = net.IPv6loopback
			}
		}
		target := (&url.URL{Scheme: "http", Host: browserAddr.String(), Path: "/"}).String()
		if err := open(target); err != nil {
			slog.Warn("open the desktop workspace in your browser", "url", target)
		}
	})
}
