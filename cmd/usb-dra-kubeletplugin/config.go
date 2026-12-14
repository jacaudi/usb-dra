package main

import (
	"fmt"

	resourceapi "k8s.io/api/resource/v1"
	"k8s.io/dynamic-resource-allocation/resourceclaim"

	"github.com/jacaudi/usb-dra/internal/usb"
)

// nodeConfigFor merges the DeviceNodeConfig entries that apply to request: this driver's opaque configs whose requests are empty or name it (or its main request), FromClass entries before FromClaim ones so the claim wins, each source in list order. Another driver's config is never parsed.
func nodeConfigFor(driverName string, configs []resourceapi.DeviceAllocationConfiguration, request string) (usb.DeviceNodeConfig, error) {
	result := resourceapi.DeviceRequestAllocationResult{Request: request}

	var merged usb.DeviceNodeConfig
	for _, source := range []resourceapi.AllocationConfigSource{resourceapi.AllocationConfigSourceClass, resourceapi.AllocationConfigSourceClaim} {
		for i, cfg := range configs {
			if cfg.Opaque == nil || cfg.Opaque.Driver != driverName {
				continue
			}
			if cfg.Source != resourceapi.AllocationConfigSourceClass && cfg.Source != resourceapi.AllocationConfigSourceClaim {
				return usb.DeviceNodeConfig{}, fmt.Errorf("request %q: status.allocation.devices.config[%d] has unknown source %q", request, i, cfg.Source)
			}
			// ConfigForResult on one entry: the library owns the request-matching rules, subrequests included.
			if cfg.Source != source || len(resourceclaim.ConfigForResult(configs[i:i+1], result)) == 0 {
				continue
			}
			c, err := usb.DecodeDeviceNodeConfig(cfg.Opaque.Parameters.Raw)
			if err != nil {
				return usb.DeviceNodeConfig{}, fmt.Errorf("request %q: status.allocation.devices.config[%d] (%s): %w", request, i, source, err)
			}
			merged = merged.Overlay(c)
		}
	}
	return merged, nil
}
