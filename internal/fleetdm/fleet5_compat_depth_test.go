package fleetdm

import (
	"runtime"
	"strings"
	"testing"
)

// A deeply nested response must not make the normalizer's memory grow with
// depth: each walked level re-encodes its subtree.
func TestFromFleet5Response_deepNestingIsBounded(t *testing.T) {
	const depth = 2000
	pad := strings.Repeat("x", 1000)
	var b strings.Builder
	for range depth {
		b.WriteString(`{"p":"` + pad + `","fleet":`)
	}
	b.WriteString(`{}`)
	b.WriteString(strings.Repeat("}", depth))
	body := []byte(b.String())

	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	if _, err := fromFleet5Response(body); err != nil {
		t.Fatalf("fromFleet5Response: %v", err)
	}
	runtime.ReadMemStats(&after)

	// Unbounded, this body allocates gigabytes; bounded, a small multiple of its 2 MB.
	if got := after.TotalAlloc - before.TotalAlloc; got > 200<<20 {
		t.Errorf("allocated %d MiB normalizing a %d KiB body", got>>20, len(body)>>10)
	}
}

// Keys outside the walked scopes are passed through untouched, even when
// they hold a key a rule would rename.
func TestFromFleet5Response_unwalkedSubtreeUntouched(t *testing.T) {
	in := `{"agent_options":{"mdm":{"apple_settings":{"x":1}}},"mdm":{"apple_settings":{"y":2}}}`
	out, err := fromFleet5Response([]byte(in))
	if err != nil {
		t.Fatal(err)
	}
	s := string(out)
	if !strings.Contains(s, `"agent_options":{"mdm":{"apple_settings":{"x":1}}}`) {
		t.Errorf("agent_options changed: %s", s)
	}
	if !strings.Contains(s, `"macos_settings":{"y":2}`) {
		t.Errorf("walked mdm scope not normalized: %s", s)
	}
}
