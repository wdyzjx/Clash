package main

/*
#include <mach/mach.h>
static int lab_stats(uint64_t *footprint, uint64_t *resident, unsigned *threads) {
 task_vm_info_data_t vm = {0};
 mach_msg_type_number_t size = TASK_VM_INFO_COUNT;
 if (task_info(mach_task_self(), TASK_VM_INFO, (task_info_t)&vm, &size) != KERN_SUCCESS) return -1;
 *footprint = vm.phys_footprint;
 *resident = vm.resident_size;
 thread_act_array_t list;
 mach_msg_type_number_t n=0;
 if (task_threads(mach_task_self(), &list, &n) != KERN_SUCCESS) return -2;
 *threads=n;
 for (unsigned i=0; i<n; i++) mach_port_deallocate(mach_task_self(),list[i]);
 vm_deallocate(mach_task_self(),(vm_address_t)list,n*sizeof(thread_t));
 return 0;
}
*/
import "C"

import (
	"runtime"

	"context"
	"fmt"
	"github.com/ProjectClash/Clash/adapter"
	"github.com/ProjectClash/Clash/bind/clash"
	K "github.com/ProjectClash/Clash/constant"
	"github.com/ProjectClash/Clash/dns"
	"github.com/ProjectClash/Clash/tunnel"
	"github.com/metacubex/tailscale/tsnet"
	D "github.com/miekg/dns"
	"io"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

func must(e error) {
	if e != nil {
		panic(e)
	}
}
func main() {
	raw := os.Args[1]
	addr, e := netip.ParseAddrPort(strings.TrimPrefix(raw, "http://"))
	must(e)
	if !addr.Addr().IsLoopback() || raw != "http://"+addr.String() {
		panic("local only")
	}
	d, e := os.MkdirTemp("", "ts-loop-")
	must(e)
	defer os.RemoveAll(d)
	must(os.Mkdir(filepath.Join(d, "tmp"), 0700))
	must(clash.Setup(&clash.SetupOptions{RuntimeProfile: "iosPacketTunnel", BasePath: d, WorkingPath: d, TempPath: filepath.Join(d, "tmp"), DisablePersistentCache: true, MaxProcs: 2}))
	mode := os.Args[2]
	ctx, cancel := context.WithTimeout(context.Background(), 720*time.Second)
	defer cancel()
	discard := func(string, ...any) {}
	host := &tsnet.Server{Dir: filepath.Join(d, "host"), ControlURL: raw, Hostname: "test-home", Logf: discard, UserLogf: discard}
	st, e := host.Up(ctx)
	if e != nil {
		panic(fmt.Errorf("host.Up %w", e))
	}
	defer host.Close()
	ip := st.TailscaleIPs[0]
	udpDst := net.UDPAddrFromAddrPort(netip.AddrPortFrom(ip, 8778))
	peerUDP, e := host.ListenPacket("udp", udpDst.String())
	must(e)
	defer peerUDP.Close()
	go func() {
		b := make([]byte, 128)
		for {
			n, from, e := peerUDP.ReadFrom(b)
			if e != nil {
				return
			}
			peerUDP.WriteTo(b[:n], from)
		}
	}()
	l, e := host.Listen("tcp", ":8778")
	must(e)
	defer l.Close()
	go func() {
		for {
			c, e := l.Accept()
			if e != nil {
				return
			}
			go func() {
				defer c.Close()
				c.SetDeadline(time.Now().Add(15 * time.Second))
				io.WriteString(c, c.RemoteAddr().(*net.TCPAddr).AddrPort().Addr().String()+"\n")
				io.Copy(c, c)
			}()
		}
	}()
	stats := func() (int, int, int) {
		r, e := http.Get(raw + "/counts")
		must(e)
		defer r.Body.Close()
		var n, m, d int
		_, e = fmt.Fscan(r.Body, &n, &m, &d)
		must(e)
		return n, m, d
	}
	verify := func(name string, N, M int) {
		deadline := time.Now().Add(6 * time.Second)
		for {
			n, m, derp := stats()
			if n == N && m == M && derp == M || time.Now().After(deadline) {
				fmt.Printf("%s nodes=%d control streams=%d relay=%d\n", name, n, m, derp)
				if n != N || m != M || derp != M {
					panic("unexpected node, stream or relay count")
				}
				return
			}
			time.Sleep(55 * time.Millisecond)
		}
	}

	cfg := map[string]any{"name": "phone-test", "type": "tailscale", "hostname": "test-client", "control-url": raw, "state-dir": "client", "udp": true}
	grace := time.Second
	if mode == "full" {
		grace = 300 * time.Second
	}
	if mode != "off" && mode != "warm" {
		cfg["idle-session-timeout"] = int(grace / time.Second)
	}
	p, err := adapter.ParseProxy(cfg)
	must(err)
	defer p.Close()
	tunnel.UpdateProxies(map[string]K.Proxy{p.Name(): p}, nil)
	sweepCtx, stop := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() { defer close(done); clash.LabRunSweep(sweepCtx, mode != "full") }()
	defer func() { stop(); <-done }()
	fmt.Println("mode", mode, "idle", cfg["idle-session-timeout"], "real ProjectClash parser + session sweep; localhost testcontrol + DERP")
	meta := func() *K.Metadata { return &K.Metadata{DstIP: ip, DstPort: 8778, NetWork: K.TCP} }
	verify("home only, after config", 1, 1)
	tcp := func() (K.Conn, string) {
		c, e := p.DialContext(ctx, meta())
		must(e)
		c.SetDeadline(time.Now().Add(8 * time.Second))
		var id string
		_, e = fmt.Fscanln(c, &id)
		must(e)
		_, e = c.Write([]byte("ping"))
		must(e)
		b := make([]byte, 4)
		_, e = io.ReadFull(c, b)
		must(e)
		if string(b) != "ping" {
			panic("echo failed")
		}
		return c, id
	}
	dnsOnly := func() error {
		r := dns.NewResolver(dns.Config{Main: []dns.NameServer{{Net: "tailscale", Addr: p.Name()}}})
		defer r.CloseQueries()
		q := new(D.Msg)
		q.SetQuestion("test-home.example.ts.net.", D.TypeA)
		req, abort := context.WithTimeout(ctx, 7*time.Second)
		defer abort()
		reply, err := r.Resolver.ExchangeContext(req, q)
		if err != nil {
			return err
		}
		for _, rr := range reply.Answer {
			if a, ok := rr.(*D.A); ok && a.A.String() == ip.String() {
				return nil
			}
		}
		return fmt.Errorf("DNS rcode=%d answers=%d expected local test peer", reply.Rcode, len(reply.Answer))
	}
	udp := func(hold bool) {
		m := meta()
		m.NetWork = K.UDP
		req, cancel := context.WithTimeout(ctx, 8*time.Second)
		defer cancel()
		pc, err := p.ListenPacketContext(req, m)
		must(err)
		if hold {
			time.Sleep(grace + 350*time.Millisecond)
			verify("open UDP", 2, 2)
		}
		must(pc.SetDeadline(time.Now().Add(6 * time.Second)))
		_, err = pc.WriteTo([]byte("udp"), udpDst)
		must(err)
		buf := make([]byte, 8)
		n, _, err := pc.ReadFrom(buf)
		must(err)
		if string(buf[:n]) != "udp" {
			panic("UDP echo failed")
		}
		must(pc.Close())
		fmt.Println("PASS UDP echo")
	}
	idle := func(dnsOnly bool) {
		start := time.Now()
		peakRelay := 0
		for {
			n, m, r := stats()
			if peakRelay < r {
				peakRelay = r
			}
			if n != 2 {
				panic("duplicate or missing identity")
			}
			elapsed := time.Since(start)
			if elapsed+25*time.Millisecond < grace && (m != 2 || (!dnsOnly && r != 2)) {
				panic(fmt.Sprintf("released too soon after %s: %d %d", elapsed, m, r))
			}
			if m == 1 && r == 1 {
				if dnsOnly {
					fmt.Println("DNS observed peak relay count", peakRelay)
				}
				fmt.Printf("PASS released at %s since last use, nodes=%d streams=%d relay=%d\n", elapsed.Round(time.Millisecond), n, m, r)
				break
			}
			if elapsed > grace+15*time.Second {
				panic(fmt.Sprintf("late idle release streams=%d relay=%d", m, r))
			}
			if mode == "full" {
				time.Sleep(500 * time.Millisecond)
			} else {
				time.Sleep(60 * time.Millisecond)
			}
		}
	}
	if mode == "dns" || mode == "udp" {
		if mode == "dns" {
			must(dnsOnly())
			fmt.Println("PASS cold DNS only")
		} else {
			udp(false)
		}
		idle(mode == "dns")
		return
	}
	c, id := tcp()
	verify("first TCP echo", 2, 2)
	if mode == "stress" || mode == "warm" {
		must(c.Close())
		sample := func(i int, ms float64, phase string) {
			var f, r C.uint64_t
			var threads C.uint
			if C.lab_stats(&f, &r, &threads) != 0 {
				panic("Mach counters unavailable")
			}
			var m runtime.MemStats
			runtime.ReadMemStats(&m)
			fmt.Printf("SAMPLE %s %d %s %.3f %d %d %d %d %d %d\n", mode, i, phase, ms, f, r, threads, runtime.NumGoroutine(), m.HeapAlloc, m.NumGC)
		}
		waitIdle := func() {
			if mode == "stress" {
				idle(false)
			} else {
				time.Sleep(1100 * time.Millisecond)
				verify("warm", 2, 2)
			}
			time.Sleep(150 * time.Millisecond)
		}
		waitIdle()
		sample(0, 0, "rest")
		for i := 1; i <= 50; i++ {
			t := time.Now()
			next, addr := tcp()
			ms := float64(time.Since(t).Microseconds()) / 1000
			if addr != id {
				panic("identity changed")
			}
			verify("active", 2, 2)
			sample(i, ms, "active")
			must(next.Close())
			waitIdle()
			sample(i, ms, "rest")
		}
		time.Sleep(5 * time.Second)
		sample(50, 0, "settled")
		runtime.GC()
		time.Sleep(500 * time.Millisecond)
		sample(50, 0, "gc")
		must(p.Close())
		verify("after Close", 2, 1)
		fmt.Println("PASS", mode)
		return
	}
	if mode == "full" {
		must(c.Close())
		idle(false)
		c2, id2 := tcp()
		must(c2.Close())
		if id != id2 {
			panic("changed IP")
		}
		verify("production timeout wake", 2, 2)
		must(p.Close())
		verify("after Close", 2, 1)
		fmt.Println("PASS production 300s idle with 10s checks, identity retained")
		return
	}
	if mode == "off" {
		must(c.Close())
		time.Sleep(33 * time.Second)
		verify("default kept after 33s", 2, 2)
		must(p.Close())
		verify("after Close", 2, 1)
		fmt.Println("PASS no opt-in preserves session")
		return
	}
	time.Sleep(grace + 350*time.Millisecond)
	verify("open TCP", 2, 2)
	_, e = c.Write([]byte("held"))
	must(e)
	b := make([]byte, 4)
	_, e = io.ReadFull(c, b)
	must(e)
	if string(b) != "held" {
		panic("held TCP failed")
	}
	must(c.Close())
	time.Sleep(360 * time.Millisecond)
	udp(true)
	idle(false)
	var wg sync.WaitGroup
	ready := make(chan struct{})
	for i := 0; i < 5; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-ready
			c2, id2 := tcp()
			defer c2.Close()
			if id != id2 {
				panic("changed IP")
			}
		}()
	}
	close(ready)
	wg.Wait()
	verify("5 concurrent TCP echoes, same IP", 2, 2)
	idle(false)
	must(dnsOnly())
	fmt.Println("PASS DNS-only restart, correct MagicDNS peer")
	idle(true)
	udp(false)
	idle(false)
	c2, id2 := tcp()
	must(c2.Close())
	if id != id2 {
		panic("changed IP")
	}
	verify("final TCP restart", 2, 2)
	must(p.Close())
	verify("final close", 2, 1)
	if err := dnsOnly(); err == nil || !strings.Contains(err.Error(), "does not provide Tailscale DNS") {
		panic(fmt.Sprintf("unregister: %v", err))
	}
	_, err = p.DialContext(ctx, meta())
	if err == nil {
		panic("reopened after close")
	}
	fmt.Println("PASS 5 generations, no duplicate node, final Close removed DNS and blocked reuse")
}
