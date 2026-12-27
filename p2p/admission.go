package p2p

import (
	"errors"
	"net"
	"net/netip"
	"sync"
	"time"
)

var ErrInvalidRemoteAddress = errors.New("invalid remote peer address")

// AdmissionLimits bounds unauthenticated inbound connection attempts per source
// IP and network prefix before a handshake goroutine is allocated.
type AdmissionLimits struct {
	PerIP int
	PerSubnet int
	Window time.Duration
	MaxTrackedSources int
}

type admissionCounter struct { windowStart time.Time; count int }

type AdmissionLimiter struct {
	mu sync.Mutex
	limits AdmissionLimits
	counters map[string]admissionCounter
	checks uint64
}

func NewAdmissionLimiter(limits AdmissionLimits) (*AdmissionLimiter, error) {
	if limits.PerIP <= 0 || limits.PerSubnet <= 0 || limits.Window <= 0 {
		return nil, errors.New("admission limits must be positive")
	}
	if limits.MaxTrackedSources <= 0 { limits.MaxTrackedSources = 8192 }
	return &AdmissionLimiter{limits: limits, counters: make(map[string]admissionCounter)}, nil
}

func sourceKeys(remoteAddress string) (string, string, error) {
	host, _, err := net.SplitHostPort(remoteAddress)
	if err != nil { return "", "", ErrInvalidRemoteAddress }
	addr, err := netip.ParseAddr(host)
	if err != nil { return "", "", ErrInvalidRemoteAddress }
	addr = addr.Unmap()
	if addr.Is6() && addr.Zone() != "" {
		addr = addr.WithZone("")
	}
	bits := 64
	if addr.Is4() { bits = 24 }
	prefix := netip.PrefixFrom(addr, bits).Masked()
	return "ip:" + addr.String(), "subnet:" + prefix.String(), nil
}

func (l *AdmissionLimiter) Allow(remoteAddress string) bool {
	return l.AllowAt(remoteAddress, time.Now())
}

// AllowAt exposes the clock boundary for deterministic window tests.
func (l *AdmissionLimiter) AllowAt(remoteAddress string, now time.Time) bool {
	ipKey, subnetKey, err := sourceKeys(remoteAddress)
	if err != nil { return false }
	l.mu.Lock()
	defer l.mu.Unlock()
	l.checks++
	if l.checks%64 == 0 || len(l.counters) >= l.limits.MaxTrackedSources {
		for key, counter := range l.counters {
			if now.Sub(counter.windowStart) >= l.limits.Window { delete(l.counters, key) }
		}
	}
	ip, ipOK := l.counters[ipKey]
	subnet, subnetOK := l.counters[subnetKey]
	if !ipOK || now.Sub(ip.windowStart) >= l.limits.Window { ip = admissionCounter{windowStart: now} }
	if !subnetOK || now.Sub(subnet.windowStart) >= l.limits.Window { subnet = admissionCounter{windowStart: now} }
	if ip.count >= l.limits.PerIP || subnet.count >= l.limits.PerSubnet { return false }
	newKeys := 0
	if _, ok := l.counters[ipKey]; !ok { newKeys++ }
	if _, ok := l.counters[subnetKey]; !ok { newKeys++ }
	if len(l.counters)+newKeys > l.limits.MaxTrackedSources {
		for key, counter := range l.counters {
			if now.Sub(counter.windowStart) >= l.limits.Window { delete(l.counters, key) }
		}
		newKeys = 0
		if _, ok := l.counters[ipKey]; !ok { newKeys++ }
		if _, ok := l.counters[subnetKey]; !ok { newKeys++ }
		if len(l.counters)+newKeys > l.limits.MaxTrackedSources { return false }
	}
	ip.count++
	subnet.count++
	l.counters[ipKey] = ip
	l.counters[subnetKey] = subnet
	return true
}

func (l *AdmissionLimiter) TrackedSources() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.counters)
}
