package main

import (
	"context"
	"strings"
	"testing"
	"time"
)

const example = "../../panels.example.json"

func TestLockedPanelsNeedLockedHub(t *testing.T) {
	err := run(context.Background(), options{panels: example, panelPassword: "secret"})
	if err == nil || !strings.Contains(err.Error(), "USP_HUB_PASSWORD") {
		t.Errorf("got %v", err)
	}
}

func TestMissingList(t *testing.T) {
	err := run(context.Background(), options{panels: "no-such-file.json"})
	if err == nil || !strings.Contains(err.Error(), "no-such-file.json") {
		t.Errorf("got %v", err)
	}
}

func TestStopsWhenTold(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	if err := run(ctx, options{panels: example, listen: "127.0.0.1:0"}); err != nil {
		t.Errorf("got %v", err)
	}
}
