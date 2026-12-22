package main

import (
	"fmt"
	"os"
	"strings"
	"testing"
	"time"
)

func TestLocalDesktopHandshake(t *testing.T) {
	if os.Getenv("PEOPLEAI_BRIDGE_TEST") != "1" {
		t.Skip()
	}
	incoming.launch("peopleai://configure/" + strings.Repeat("a", 64))
	stop, err := startBridge()
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	fmt.Println("ready")
	for i := 0; i < 200; i++ {
		time.Sleep(100 * time.Millisecond)
		suffix, id := incoming.pending(false, "")
		if suffix != "" {
			key, _ := incoming.pending(true, id)
			if key != "sk-demo-only-1234" {
				t.Fatal("unexpected")
			}
			return
		}
	}
	t.Fatal("no request")
}
