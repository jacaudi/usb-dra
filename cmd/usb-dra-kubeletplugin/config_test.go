package main

import (
	"fmt"
	"os"
	"reflect"
	"strings"
	"testing"

	resourceapi "k8s.io/api/resource/v1"
	"k8s.io/apimachinery/pkg/runtime"

	"github.com/jacaudi/usb-dra/internal/usb"
)

// nodeCfg is one opaque DeviceNodeConfig entry from source for requests, with fields given as raw JSON members such as `"uid":1000`.
func nodeCfg(source string, requests []string, fields string) resourceapi.DeviceAllocationConfiguration {
	params := `{"apiVersion":"usb.jacaudi.dev/v1alpha1","kind":"DeviceNodeConfig"`
	if fields != "" {
		params += "," + fields
	}
	return opaqueCfg(source, requests, usb.DriverName, params+"}")
}

func opaqueCfg(source string, requests []string, driver, params string) resourceapi.DeviceAllocationConfiguration {
	return resourceapi.DeviceAllocationConfiguration{
		Source:   resourceapi.AllocationConfigSource(source),
		Requests: requests,
		DeviceConfiguration: resourceapi.DeviceConfiguration{
			Opaque: &resourceapi.OpaqueDeviceConfiguration{Driver: driver, Parameters: runtime.RawExtension{Raw: []byte(params)}},
		},
	}
}

func TestNodeConfigFor(t *testing.T) {
	const class, claim = resourceapi.AllocationConfigSourceClass, resourceapi.AllocationConfigSourceClaim
	uid := func(v uint32) usb.DeviceNodeConfig { return usb.DeviceNodeConfig{UID: new(v)} }

	tests := []struct {
		name    string
		request string
		configs []resourceapi.DeviceAllocationConfiguration
		want    usb.DeviceNodeConfig
	}{
		{name: "no config", request: "lora"},
		{
			name:    "empty requests apply to every request",
			request: "lora",
			configs: []resourceapi.DeviceAllocationConfiguration{nodeCfg(claim, nil, `"uid":1000`)},
			want:    uid(1000),
		},
		{
			name:    "named request applies",
			request: "lora",
			configs: []resourceapi.DeviceAllocationConfiguration{nodeCfg(claim, []string{"radio", "lora"}, `"uid":1000`)},
			want:    uid(1000),
		},
		{
			name:    "other request is skipped",
			request: "lora",
			configs: []resourceapi.DeviceAllocationConfiguration{nodeCfg(claim, []string{"radio"}, `"uid":1000`)},
		},
		{
			name:    "main request name covers its subrequests",
			request: "lora/primary",
			configs: []resourceapi.DeviceAllocationConfiguration{nodeCfg(claim, []string{"lora"}, `"uid":1000`)},
			want:    uid(1000),
		},
		{
			name:    "other subrequest is skipped",
			request: "lora/primary",
			configs: []resourceapi.DeviceAllocationConfiguration{nodeCfg(claim, []string{"lora/backup"}, `"uid":1000`)},
		},
		{
			name:    "another driver's config is ignored, even when it is not ours to parse",
			request: "lora",
			configs: []resourceapi.DeviceAllocationConfiguration{opaqueCfg(claim, nil, "gpu.example.com", `{"sharing":"time-sliced"}`)},
		},
		{
			name:    "claim wins over class, even when listed first",
			request: "lora",
			configs: []resourceapi.DeviceAllocationConfiguration{
				nodeCfg(claim, nil, `"uid":1000`),
				nodeCfg(class, []string{"lora"}, `"uid":0,"gid":20,"fileMode":384`),
			},
			want: usb.DeviceNodeConfig{UID: new(uint32(1000)), GID: new(uint32(20)), FileMode: new(os.FileMode(0o600))},
		},
		{
			name:    "list order within a source: later wins",
			request: "lora",
			configs: []resourceapi.DeviceAllocationConfiguration{
				nodeCfg(class, nil, `"uid":1,"gid":1`),
				nodeCfg(class, nil, `"uid":2`),
				nodeCfg(claim, nil, `"fileMode":416`),
				nodeCfg(claim, nil, `"fileMode":432`),
			},
			want: usb.DeviceNodeConfig{UID: new(uint32(2)), GID: new(uint32(1)), FileMode: new(os.FileMode(0o660))},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := nodeConfigFor(usb.DriverName, tt.configs, tt.request)
			if err != nil {
				t.Fatalf("nodeConfigFor: %v", err)
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("got %s, want %s", got, tt.want)
			}
		})
	}
}

func TestNodeConfigForInvalid(t *testing.T) {
	configs := []resourceapi.DeviceAllocationConfiguration{
		nodeCfg(resourceapi.AllocationConfigSourceClass, nil, `"uid":1000`),
		nodeCfg(resourceapi.AllocationConfigSourceClaim, []string{"radio"}, `"uid":-5`),
		nodeCfg(resourceapi.AllocationConfigSourceClaim, []string{"lora"}, `"fileMode":2541`),
	}

	_, err := nodeConfigFor(usb.DriverName, configs, "lora")
	if err == nil {
		t.Fatal("want an error for fileMode 04755, got nil")
	}
	// Names the request, the source and its position in the claim's config list, and the field.
	for _, want := range []string{`request "lora"`, "FromClaim", "config[2]", "fileMode 2541 (04755)"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q lacks %q", err, want)
		}
	}

	// The invalid entry for "radio" is not this request's concern.
	if _, err := nodeConfigFor(usb.DriverName, configs[:2], "lora"); err != nil {
		t.Errorf("a bad config for another request failed this one: %v", err)
	}
}

func TestNodeConfigForRejectsUnknownSource(t *testing.T) {
	configs := []resourceapi.DeviceAllocationConfiguration{nodeCfg("FromSomewhere", nil, `"uid":1000`)}
	_, err := nodeConfigFor(usb.DriverName, configs, "lora")
	if err == nil || !strings.Contains(err.Error(), fmt.Sprintf("source %q", "FromSomewhere")) {
		t.Fatalf("err = %v, want an unknown-source error", err)
	}
}
