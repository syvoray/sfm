// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package cli

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestFakeAICommandServesUntilCancelled(t *testing.T) {
	addr := freeAddr(t)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan int, 1)
	go func() {
		code, _, _ := run(t, ctx, nil, "fakeai", "--addr", addr)
		done <- code
	}()
	deadline := time.Now().Add(5 * time.Second)
	for {
		resp, err := http.Get("http://" + addr + "/v1/models")
		if err == nil {
			_ = resp.Body.Close()
			if resp.StatusCode == 200 {
				break
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("fakeai did not answer: %v", err)
		}
		time.Sleep(20 * time.Millisecond)
	}
	cancel()
	select {
	case code := <-done:
		if code != 0 {
			t.Errorf("exit code %d", code)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("fakeai did not stop")
	}
}

func TestFakeAICommandRejectsUnknownFlags(t *testing.T) {
	code, _, errs := run(t, context.Background(), nil, "fakeai", "--port", "1")
	if code != 2 || !strings.Contains(errs, "flag provided but not defined: -port") {
		t.Errorf("code %d, stderr %q", code, errs)
	}
}
