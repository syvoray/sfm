// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

// Package qdranttest gives tests a Qdrant client and a collection prefix of their own on a shared
// container.
package qdranttest

import (
	"context"
	"fmt"
	"net"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/qdrant/go-client/qdrant"
	"github.com/testcontainers/testcontainers-go"
	tcqdrant "github.com/testcontainers/testcontainers-go/modules/qdrant"
	"github.com/testcontainers/testcontainers-go/wait"
)

// Image is the Qdrant version the project pins (the owner runs 1.19.2).
const Image = "qdrant/qdrant:v1.19.2"

// startDeadline bounds the wait for the gRPC port: the module's default of 5 s per port is too
// short on a loaded machine.
const startDeadline = 90 * time.Second

// cleanupWait bounds the deletion of a test's aliases and collections.
const cleanupWait = 30 * time.Second

var (
	once     sync.Once
	addr     string
	startErr error
)

// Addr returns host:port of the gRPC endpoint of a Qdrant container shared by the whole test
// binary and started on first use. The test is skipped when SFM_TEST_NO_DOCKER=1.
func Addr(t testing.TB) string {
	t.Helper()
	if os.Getenv("SFM_TEST_NO_DOCKER") == "1" {
		t.Skip("SFM_TEST_NO_DOCKER=1: skipping a test that needs Qdrant")
	}
	once.Do(start)
	if startErr != nil {
		t.Fatalf("qdranttest: start %s: %v", Image, startErr)
	}
	return addr
}

func start() {
	ctx := context.Background()
	ctr, err := tcqdrant.Run(ctx, Image,
		testcontainers.WithWaitStrategyAndDeadline(startDeadline, wait.ForListeningPort("6334/tcp")))
	if err != nil {
		startErr = err
		return
	}
	endpoint, err := ctr.GRPCEndpoint(ctx)
	if err != nil {
		startErr = err
		return
	}
	host, port, err := net.SplitHostPort(endpoint)
	if err != nil {
		startErr = fmt.Errorf("gRPC endpoint %q: %w", endpoint, err)
		return
	}
	if host == "localhost" {
		host = "127.0.0.1" // Docker publishes the port on IPv4: gRPC would try ::1 first
	}
	addr = net.JoinHostPort(host, port)
}

// New returns a client for the shared container and a collection prefix unique to the test
// ("t" and 12 hex digits). Aliases and collections whose names start with the prefix are deleted
// when the test ends.
func New(t testing.TB) (*qdrant.Client, string) {
	t.Helper()
	host, portText, err := net.SplitHostPort(Addr(t))
	if err != nil {
		t.Fatalf("qdranttest: address: %v", err)
	}
	port, err := strconv.Atoi(portText)
	if err != nil {
		t.Fatalf("qdranttest: port %q: %v", portText, err)
	}
	c, err := qdrant.NewClient(&qdrant.Config{Host: host, Port: port, SkipCompatibilityCheck: true, PoolSize: 1})
	if err != nil {
		t.Fatalf("qdranttest: client: %v", err)
	}
	prefix := "t" + strings.ReplaceAll(uuid.NewString(), "-", "")[:12]
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), cleanupWait)
		defer cancel()
		defer func() { _ = c.Close() }()
		aliases, err := c.ListAliases(ctx)
		if err != nil {
			t.Errorf("qdranttest: list aliases: %v", err)
			return
		}
		for _, a := range aliases {
			if name := a.GetAliasName(); strings.HasPrefix(name, prefix) {
				if err := c.DeleteAlias(ctx, name); err != nil {
					t.Errorf("qdranttest: delete alias %s: %v", name, err)
				}
			}
		}
		names, err := c.ListCollections(ctx)
		if err != nil {
			t.Errorf("qdranttest: list collections: %v", err)
			return
		}
		for _, name := range names {
			if strings.HasPrefix(name, prefix) {
				if err := c.DeleteCollection(ctx, name); err != nil {
					t.Errorf("qdranttest: delete collection %s: %v", name, err)
				}
			}
		}
	})
	return c, prefix
}
