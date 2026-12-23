// Test-only hooks in the simulated Tailscale transport.
package magicsock

import (
	"encoding/binary"
	"net/netip"
	"sync"

	"github.com/metacubex/tailscale-wireguard-go/device"
)

func labIsResponse(b []byte) bool {
	return len(b) == device.MessageResponseSize && binary.LittleEndian.Uint32(b) == device.MessageResponseType
}

type labPorts struct{ v4, v6 uint16 }

var labBindings struct {
	sync.Mutex
	prior, current labPorts
}

// Rotate exactly once per wake, including when a port was reused.
func LabRotatePorts() {
	labBindings.Lock()
	labBindings.prior = labBindings.current
	labBindings.current = labPorts{}
	labBindings.Unlock()
}

// This fixture has one initiator. Compare only in memory. Never log port values.
// The caller checks that no peer-initiated handshakes occurred in a sample.
func (c *Conn) labRoute(b []byte, udp netip.AddrPort, relay bool) {
	if looksLikeInitiationMsg(b) {
		ports := labPorts{c.pconn4.Port(), c.pconn6.Port()}
		labBindings.Lock()
		labBindings.current = ports
		labBindings.Unlock()
		if udp.IsValid() {
			c.logf("lab-udp-init")
		}
		return
	}
	if !labIsResponse(b) {
		return
	}
	if relay {
		c.logf("lab-response-via-derp")
	}
	if !udp.IsValid() {
		return
	}
	labBindings.Lock()
	old, now := labBindings.prior, labBindings.current
	labBindings.Unlock()
	previous, current := old.v4, now.v4
	if udp.Addr().Is6() && !udp.Addr().Is4In6() {
		previous, current = old.v6, now.v6
	}
	switch {
	case udp.Port() != 0 && udp.Port() == current:
		c.logf("lab-response-udp-current")
	case udp.Port() != 0 && udp.Port() == previous:
		c.logf("lab-response-udp-prior")
	default:
		c.logf("lab-response-udp-other")
	}
}
