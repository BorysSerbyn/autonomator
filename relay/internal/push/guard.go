package push

import (
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"syscall"
	"time"
)

const timeout = 15 * time.Second

var ErrRefused = errors.New("refused: a loopback or link-local address")

func noRedirect(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }

func refused(ip netip.Addr) bool {
	ip = ip.Unmap().WithZone("")
	return ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsUnspecified() || ip.Is4() && ip.As4()[0] == 0
}

func refuse(_, address string, _ syscall.RawConn) error {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return err
	}
	ip, err := netip.ParseAddr(host)
	if err != nil {
		return err
	}
	if refused(ip) {
		return fmt.Errorf("%s: %w", ip.WithZone(""), ErrRefused)
	}
	return nil
}

func guarded() *http.Client {
	dialer := &net.Dialer{Timeout: 10 * time.Second, Control: refuse}
	transport := &http.Transport{
		DialContext:         dialer.DialContext,
		ForceAttemptHTTP2:   true,
		TLSHandshakeTimeout: 10 * time.Second,
		IdleConnTimeout:     90 * time.Second,
		MaxIdleConns:        20,
	}
	return &http.Client{Timeout: timeout, Transport: transport, CheckRedirect: noRedirect}
}
