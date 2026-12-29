package main

import (
	"net"
	"os"
	"strings"
	"testing"
)

func TestTheHomeNetworkIsOnlyIPv4(t *testing.T) {
	unit, err := os.ReadFile("../files/etc/systemd/system/ps4-panel.service.in")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(unit), "-listen 0.0.0.0:80 ") {
		t.Error("the unit does not say 0.0.0.0")
	}
	for listen, want := range map[string]string{"0.0.0.0:80": "tcp4", "127.0.0.1:80": "tcp4", ":80": "tcp", "[::1]:80": "tcp"} {
		if got := networkOf(listen); got != want {
			t.Errorf("%s listens on %s, want %s", listen, got, want)
		}
	}
	listener, err := net.Listen(networkOf("0.0.0.0:0"), "0.0.0.0:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	_, port, _ := net.SplitHostPort(listener.Addr().String())
	if conn, err := net.Dial("tcp", net.JoinHostPort("::1", port)); err == nil {
		conn.Close()
		t.Error("it also answers on IPv6")
	}
}
