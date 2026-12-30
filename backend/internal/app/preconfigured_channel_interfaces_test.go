package app

import (
	"path/filepath"
	"strings"
	"testing"

	"yingce/backend/internal/protocol"
)

func TestPreconfiguredSystemChannelModelsResolveInterfaces(t *testing.T) {
	t.Setenv("CANVAS_OFFICIAL_PLUGIN_DIR", filepath.Join("..", "..", "..", "plugin-packages"))

	svc, _ := newChannelModelTestService(t)
	runtime, err := newPluginRuntime(svc.dataDir)
	if err != nil {
		t.Fatalf("newPluginRuntime() error = %v", err)
	}
	svc.pluginRuntime = runtime
	if err := svc.EnsureSystemChannelModels(); err != nil {
		t.Fatalf("EnsureSystemChannelModels() error = %v", err)
	}

	registry := svc.protocolRegistry()
	builtins := protocol.Builtins()

	resolveForModel := func(capability, iface string) error {
		if err := validateGenerationInterfaceWithRegistry(registry, capability, iface); err == nil {
			return nil
		} else if _, ok := builtins.Resolve(strings.TrimSpace(iface)); ok {
			return validateGenerationInterfaceWithRegistry(builtins, capability, iface)
		} else {
			return err
		}
	}

	presets := defaultPreconfiguredSystemChannels()
	if len(presets) == 0 {
		t.Fatal("defaultPreconfiguredSystemChannels() returned empty list")
	}
	for _, preset := range presets {
		for _, m := range preset.models {
			if err := resolveForModel(m.capability, string(m.protocol)); err != nil {
				t.Fatalf("preset channel %q model %q (capability=%s, protocol=%q) failed to resolve: %v",
					preset.name, m.modelKey, m.capability, m.protocol, err)
			}
		}
	}

	channels, err := svc.repo.SystemChannels(true)
	if err != nil {
		t.Fatal(err)
	}
	var checkedEnabled int
	for _, ch := range channels {
		models, err := svc.repo.ChannelModels(ch.ID, false)
		if err != nil {
			t.Fatal(err)
		}
		for _, cm := range models {
			if !cm.Enabled {
				continue
			}
			checkedEnabled++
			if err := resolveForModel(cm.Capability, string(cm.Protocol)); err != nil {
				t.Fatalf("system channel %q (%s) enabled model %q (capability=%s, protocol=%q) failed to resolve: %v",
					ch.Name, ch.ID, cm.ModelKey, cm.Capability, cm.Protocol, err)
			}
		}
	}
	if checkedEnabled == 0 {
		t.Fatal("expected at least one enabled preconfigured system channel model")
	}
}
