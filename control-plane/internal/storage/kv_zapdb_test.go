package storage

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/hanzoai/agents/control-plane/pkg/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestZapDB_MemoryAndEventsRoundTrip(t *testing.T) {
	ctx := context.Background()
	tempDir := t.TempDir()
	cfg := StorageConfig{
		Mode: "local",
		Local: LocalStorageConfig{
			DatabasePath: filepath.Join(tempDir, "hanzo-agents.db"),
			KVStorePath:  filepath.Join(tempDir, "hanzo-agents.zapdb"),
		},
	}

	ls := NewLocalStorage(cfg.Local)
	require.NoError(t, ls.Initialize(ctx, cfg))

	// Invalid scope must fail.
	err := ls.SetMemory(ctx, &types.Memory{
		Scope:   "nonexistent",
		ScopeID: "id1",
		Key:     "k1",
		Data:    json.RawMessage(`"v"`),
	})
	require.Error(t, err)

	// Set, get, list, delete memory.
	m1 := &types.Memory{Scope: "workflow", ScopeID: "wf-1", Key: "alpha", Data: json.RawMessage(`{"x":1}`)}
	m2 := &types.Memory{Scope: "workflow", ScopeID: "wf-1", Key: "beta", Data: json.RawMessage(`{"x":2}`)}
	mOther := &types.Memory{Scope: "workflow", ScopeID: "wf-2", Key: "gamma", Data: json.RawMessage(`{"x":3}`)}

	require.NoError(t, ls.SetMemory(ctx, m1))
	require.NoError(t, ls.SetMemory(ctx, m2))
	require.NoError(t, ls.SetMemory(ctx, mOther))

	got, err := ls.GetMemory(ctx, "workflow", "wf-1", "alpha")
	require.NoError(t, err)
	assert.JSONEq(t, `{"x":1}`, string(got.Data))

	listed, err := ls.ListMemory(ctx, "workflow", "wf-1")
	require.NoError(t, err)
	require.Len(t, listed, 2)

	// Store events and verify monotonic 1-based IDs + filtering.
	ev1 := &types.MemoryChangeEvent{Scope: "workflow", ScopeID: "wf-1", Key: "user.name", Action: "set", Data: json.RawMessage(`"alice"`)}
	ev2 := &types.MemoryChangeEvent{Scope: "global", ScopeID: "global", Key: "sys.mode", Action: "set", Data: json.RawMessage(`"prod"`)}
	require.NoError(t, ls.StoreEvent(ctx, ev1))
	require.NoError(t, ls.StoreEvent(ctx, ev2))
	assert.Equal(t, "1", ev1.ID)
	assert.Equal(t, "2", ev2.ID)

	wfScope := "workflow"
	filtered, err := ls.GetEventHistory(ctx, types.EventFilter{Scope: &wfScope, Patterns: []string{"user.*"}})
	require.NoError(t, err)
	require.Len(t, filtered, 1)
	assert.Equal(t, "user.name", filtered[0].Key)

	require.NoError(t, ls.HealthCheck(ctx))
	require.NoError(t, ls.Close(ctx))

	// Reopen ZapDB from disk (cold cache) and verify persistence.
	cfg2 := cfg
	cfg2.Local.DatabasePath = filepath.Join(tempDir, "hanzo-agents-reopen.db")
	ls2 := NewLocalStorage(cfg2.Local)
	require.NoError(t, ls2.Initialize(ctx, cfg2))
	defer ls2.Close(ctx)

	got2, err := ls2.GetMemory(ctx, "workflow", "wf-1", "alpha")
	require.NoError(t, err)
	assert.JSONEq(t, `{"x":1}`, string(got2.Data))

	require.NoError(t, ls2.DeleteMemory(ctx, "workflow", "wf-1", "alpha"))
	_, err = ls2.GetMemory(ctx, "workflow", "wf-1", "alpha")
	require.Error(t, err)

	history, err := ls2.GetEventHistory(ctx, types.EventFilter{})
	require.NoError(t, err)
	require.Len(t, history, 2)
}

func TestZapDB_LegacyRegularFilePathFallback(t *testing.T) {
	ctx := context.Background()
	tempDir := t.TempDir()
	legacyFile := filepath.Join(tempDir, "hanzo-agents.bolt")
	require.NoError(t, os.WriteFile(legacyFile, []byte("legacy-bolt-placeholder"), 0600))

	cfg := StorageConfig{
		Mode: "local",
		Local: LocalStorageConfig{
			DatabasePath: filepath.Join(tempDir, "hanzo-agents.db"),
			KVStorePath:  legacyFile,
		},
	}

	ls := NewLocalStorage(cfg.Local)
	require.NoError(t, ls.Initialize(ctx, cfg))
	defer ls.Close(ctx)

	require.NoError(t, ls.SetMemory(ctx, &types.Memory{
		Scope:   "global",
		ScopeID: "global",
		Key:     "k",
		Data:    json.RawMessage(`"ok"`),
	}))
	_, err := os.Stat(legacyFile + ".zapdb")
	require.NoError(t, err)

	// Verify cleanupExpiredEvents works cleanly without error.
	ls.cleanupExpiredEvents()
	_, err = ls.AcquireLock(ctx, "lock-k", time.Second)
	require.NoError(t, err)
}
