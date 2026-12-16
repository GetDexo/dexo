package nettools

import (
	"testing"
	"time"
)

func TestCompactIPv4RoundTrip(t *testing.T) {
	for _, address := range []string{"127.0.0.1:6881", "192.0.2.4:1", "255.255.255.255:65535"} {
		encoded := DottedPortToBinary(address)
		if len(encoded) != 6 || BinaryToDottedPort(encoded) != address {
			t.Fatalf("round trip %q failed", address)
		}
	}
	for _, address := range []string{"[::1]:6881", "bad:6881", "127.0.0.1:0", "127.0.0.1:65536"} {
		if DottedPortToBinary(address) != "" {
			t.Fatalf("accepted invalid address %q", address)
		}
	}
	for _, compact := range []string{"", "abcde", "abcdefg", string([]byte{127, 0, 0, 1, 0, 0})} {
		if BinaryToDottedPort(compact) != "" {
			t.Fatalf("accepted invalid compact address %q", compact)
		}
	}
}

func TestThrottleWindowAndCapacity(t *testing.T) {
	throttle := NewThrottler(2, 2)
	now := time.Unix(1000, 0)
	throttle.clock = func() time.Time { return now }
	if !throttle.CheckBlock("a") || !throttle.CheckBlock("a") || throttle.CheckBlock("a") {
		t.Fatal("two requests should pass and third should be blocked")
	}
	if !throttle.CheckBlock("b") || !throttle.CheckBlock("c") {
		t.Fatal("independent hosts should pass")
	}
	if len(throttle.hosts) != 2 {
		t.Fatalf("retained %d hosts, want 2", len(throttle.hosts))
	}
	now = now.Add(time.Minute + time.Second)
	if !throttle.CheckBlock("a") {
		t.Fatal("window did not expire")
	}
	throttle.Stop()
	if len(throttle.hosts) != 0 {
		t.Fatal("Stop did not clear retained state")
	}
}
