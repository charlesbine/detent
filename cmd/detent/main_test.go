package main

import "testing"

func TestRequireLoopback(t *testing.T) {
	for _, address := range []string{"127.0.0.1:7777", "[::1]:7777", "localhost:7777"} {
		if err := requireLoopback(address); err != nil {
			t.Fatalf("requireLoopback(%q) = %v", address, err)
		}
	}
	for _, address := range []string{"0.0.0.0:7777", "192.168.1.2:7777"} {
		if err := requireLoopback(address); err == nil {
			t.Fatalf("requireLoopback(%q) accepted remote bind", address)
		}
	}
}
