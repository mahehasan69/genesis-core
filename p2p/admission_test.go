package p2p

import (
	"sync"
	"testing"
	"time"
)

func TestAdmissionLimiterEnforcesPerIPWindow(t *testing.T) {
	now := time.Unix(1000, 0)
	limiter, err := NewAdmissionLimiter(AdmissionLimits{PerIP: 2, PerSubnet: 10, Window: time.Minute})
	if err != nil { t.Fatal(err) }
	for i := 0; i < 2; i++ {
		if !limiter.AllowAt("192.0.2.10:1234", now) { t.Fatalf("attempt %d unexpectedly rejected", i+1) }
	}
	if limiter.AllowAt("192.0.2.10:4321", now) { t.Fatal("third attempt from same IP passed") }
	if !limiter.AllowAt("192.0.2.10:1234", now.Add(time.Minute)) { t.Fatal("attempt was not allowed after window reset") }
}

func TestAdmissionLimiterEnforcesSubnetWindow(t *testing.T) {
	now := time.Unix(1000, 0)
	limiter, err := NewAdmissionLimiter(AdmissionLimits{PerIP: 10, PerSubnet: 2, Window: time.Minute})
	if err != nil { t.Fatal(err) }
	if !limiter.AllowAt("198.51.100.1:1", now) || !limiter.AllowAt("198.51.100.2:1", now) { t.Fatal("initial subnet attempts unexpectedly rejected") }
	if limiter.AllowAt("198.51.100.3:1", now) { t.Fatal("third address in same /24 passed subnet limit") }
	if !limiter.AllowAt("198.51.101.1:1", now) { t.Fatal("different /24 was incorrectly throttled") }
}

func TestAdmissionLimiterHandlesIPv6Prefixes(t *testing.T) {
	now := time.Unix(1000, 0)
	limiter, err := NewAdmissionLimiter(AdmissionLimits{PerIP: 10, PerSubnet: 1, Window: time.Minute})
	if err != nil { t.Fatal(err) }
	if !limiter.AllowAt("[2001:db8:1::1]:1", now) { t.Fatal("first IPv6 source rejected") }
	if limiter.AllowAt("[2001:db8:1::2]:1", now) { t.Fatal("second source in same /64 passed") }
	if !limiter.AllowAt("[2001:db8:2::1]:1", now) { t.Fatal("different IPv6 /64 incorrectly throttled") }
}

func TestAdmissionLimiterRejectsMalformedAddresses(t *testing.T) {
	limiter, err := NewAdmissionLimiter(AdmissionLimits{PerIP: 2, PerSubnet: 2, Window: time.Minute})
	if err != nil { t.Fatal(err) }
	for _, address := range []string{"", "not-an-address", "example.com:3030", "192.0.2.1", "host:bad"} {
		if limiter.Allow(address) { t.Fatalf("malformed address %q was admitted", address) }
	}
}

func TestAdmissionLimiterBoundsTrackedSources(t *testing.T) {
	now := time.Unix(1000, 0)
	limiter, err := NewAdmissionLimiter(AdmissionLimits{PerIP: 10, PerSubnet: 10, Window: time.Minute, MaxTrackedSources: 4})
	if err != nil { t.Fatal(err) }
	if !limiter.AllowAt("192.0.2.1:1", now) { t.Fatal("first source rejected") }
	if !limiter.AllowAt("192.0.2.2:1", now) { t.Fatal("second source in tracked subnet rejected") }
	if limiter.AllowAt("198.51.100.1:1", now) { t.Fatal("new source exceeded bounded tracking capacity") }
	if limiter.TrackedSources() > 4 { t.Fatalf("tracking map grew beyond limit: %d", limiter.TrackedSources()) }
	if !limiter.AllowAt("198.51.100.1:1", now.Add(time.Minute)) { t.Fatal("expired source entries were not reclaimed") }
}

func TestAdmissionLimiterConcurrentAttemptsNeverExceedIPBudget(t *testing.T) {
	limiter, err := NewAdmissionLimiter(AdmissionLimits{PerIP: 7, PerSubnet: 100, Window: time.Minute})
	if err != nil { t.Fatal(err) }
	now := time.Unix(1000, 0)
	var wg sync.WaitGroup
	var mu sync.Mutex
	accepted := 0
	for i := 0; i < 100; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if limiter.AllowAt("203.0.113.5:3030", now) { mu.Lock(); accepted++; mu.Unlock() }
		}()
	}
	wg.Wait()
	if accepted != 7 { t.Fatalf("accepted %d attempts, want exactly 7", accepted) }
}

func TestAdmissionLimiterNormalizesScopedIPv6Sources(t *testing.T) {
	now := time.Unix(1000, 0)
	limiter, err := NewAdmissionLimiter(AdmissionLimits{PerIP: 10, PerSubnet: 1, Window: time.Minute})
	if err != nil { t.Fatal(err) }
	if !limiter.AllowAt("[fe80::1%eth0]:3030", now) { t.Fatal("first scoped IPv6 source rejected") }
	if limiter.AllowAt("[fe80::2%eth1]:3030", now) { t.Fatal("same IPv6 /64 with different interface zones bypassed subnet budget") }
}
