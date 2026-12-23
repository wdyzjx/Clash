package main

import (
	"crypto/tls"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"sync/atomic"
	"tailscale.com/derp/derpserver"
	"tailscale.com/net/stun"
	"tailscale.com/tailcfg"
	"tailscale.com/tstest/integration/testcontrol"
	"tailscale.com/types/key"
	"tailscale.com/types/logger"
)

func main() {
	log.SetOutput(io.Discard)
	var maps atomic.Int64
	var derp atomic.Int64
	relay := derpserver.New(key.NewNode(), logger.Discard)
	defer relay.Close()
	h := derpserver.Handler(relay)
	d := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Upgrade") != "" {
			derp.Add(1)
			defer derp.Add(-1)
		}
		h.ServeHTTP(w, r)
	}))
	d.Config.TLSNextProto = make(map[string]func(*http.Server, *tls.Conn, http.Handler))
	d.StartTLS()
	defer d.Close()
	port := -1
	var sock *net.UDPConn
	if os.Getenv("CHECK_STUN") == "1" {
		var err error
		sock, err = net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
		if err != nil {
			panic(err)
		}
		defer sock.Close()
		port = sock.LocalAddr().(*net.UDPAddr).Port
		go func() {
			b := make([]byte, 1400)
			for {
				n, addr, e := sock.ReadFromUDPAddrPort(b)
				if e != nil {
					return
				}
				id, e := stun.ParseBindingRequest(b[:n])
				if e != nil {
					continue
				}
				sock.WriteToUDPAddrPort(stun.Response(id, addr), addr)
			}
		}()
	}
	dm := &tailcfg.DERPMap{Regions: map[int]*tailcfg.DERPRegion{
		1: {RegionID: 1, RegionCode: "local", Nodes: []*tailcfg.DERPNode{{Name: "1a", RegionID: 1, HostName: "127.0.0.1", IPv4: "127.0.0.1", IPv6: "none", STUNPort: port, DERPPort: d.Listener.Addr().(*net.TCPAddr).Port, InsecureForTests: true}}},
	}}
	c := &testcontrol.Server{DERPMap: dm, MagicDNSDomain: "example.ts.net", DNSConfig: &tailcfg.DNSConfig{Proxied: true}, Logf: logger.Discard, AllNodesSameUser: true}
	c.HoldMapRequest = func(q *tailcfg.MapRequest) func() {
		if !q.Stream {
			return nil
		}
		maps.Add(1)
		return func() { maps.Add(-1) }
	}
	mux := http.NewServeMux()
	mux.Handle("/", c)
	mux.HandleFunc("/counts", func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprintf(w, "%d %d %d", len(c.AllNodes()), maps.Load(), derp.Load())
	})
	c.HTTPTestServer = httptest.NewUnstartedServer(mux)
	c.HTTPTestServer.Start()
	fmt.Println(c.HTTPTestServer.URL)
	io.Copy(io.Discard, os.Stdin)
	c.HTTPTestServer.CloseClientConnections()
}
