// Injected only by the simulator lab's Go overlay.
package outbound

import (
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/metacubex/tailscale/wgengine/magicsock"
)

var labTrace struct {
	sync.Mutex
	start time.Time
	rows  []labEvent
}

type labEvent struct {
	us          int64
	side, label string
}

func LabStart() {
	magicsock.LabRotatePorts()
	labTrace.Lock()
	defer labTrace.Unlock()
	labTrace.rows = labTrace.rows[:0]
	labTrace.start = time.Now()
}

func labMark(side, label string) {
	labTrace.Lock()
	defer labTrace.Unlock()
	if !labTrace.start.IsZero() {
		labTrace.rows = append(labTrace.rows, labEvent{time.Since(labTrace.start).Microseconds(), side, label})
	}
}

func LabFinish(i int) float64 {
	labTrace.Lock()
	us := time.Since(labTrace.start).Microseconds()
	labTrace.start = time.Time{}
	rows := labTrace.rows
	labTrace.Unlock()
	fmt.Printf("PHASE %d 0 client dial\n", i)
	for _, r := range rows {
		fmt.Printf("PHASE %d %d %s %s\n", i, r.us, r.side, r.label)
	}
	fmt.Printf("PHASE %d %d client echo\n", i, us)
	return float64(us) / 1000
}

// Only fixed labels reach the timeline. Never emit dynamic log text or addresses.
var labLabels = [...]struct{ match, label string }{
	{"PollNetMap: stream=true", "control_poll"},
	{"mapRoutine: netmap received", "netmap"},
	{"magicsock: adding connection to derp-", "derp_start"},
	{"magicsock: derp-1 connected", "derp_connected"},
	{"magicsock: derp-1 does not know about peer", "derp_unknown_peer"},
	{"Sending handshake initiation", "wg_send_init"},
	{"Received handshake initiation", "wg_got_init"},
	{"Sending handshake response", "wg_send_resp"},
	{"Received handshake response", "wg_got_resp"},
	{"Handshake did not complete", "wg_retry_timer"},
	{"Received invalid response message", "wg_resp_not_accepted"},
	{"Received invalid initiation message", "wg_init_not_accepted"},
	{"Failed to send handshake", "wg_send_error"},
	{"lab-trusted-udp", "trusted_udp"},
	{"lab-no-trusted-udp", "no_trusted_udp"},
	{"lab-udp-write-ok", "udp_write_no_error"},
	{"lab-udp-write-err", "udp_write_error"},
	{"lab-udp-init", "udp_select_init"},
	{"lab-response-via-derp", "derp_select_resp"},
	{"lab-response-udp-current", "udp_select_resp_current"},
	{"lab-response-udp-prior", "udp_select_resp_prior"},
	{"lab-response-udp-other", "udp_select_resp_other"},
	{"lab-udp-recv-resp", "udp_read_resp"},
	{"lab-udp-recv-init", "udp_read_init"},
	{"lab-relay-send-init", "derp_write_init"},
	{"lab-relay-send-resp", "derp_write_resp"},
	{"lab-relay-recv-init", "derp_read_init"},
	{"lab-relay-recv-resp", "derp_read_resp"},
	{"lab-relay-send-error", "derp_write_error"},
}

func labLog(side, format string, args ...any) {
	s := fmt.Sprintf(format, args...)
	for _, v := range labLabels {
		if strings.Contains(s, v.match) {
			labMark(side, v.label)
			return
		}
	}
}

func LabPeerLog(format string, args ...any) {
	labLog("peer", format, args...)
}
