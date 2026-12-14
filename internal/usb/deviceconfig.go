package usb

import (
	"errors"
	"fmt"
	"math"
	"os"
	"strings"

	kjson "sigs.k8s.io/json"
)

// The opaque parameters a DeviceClass or ResourceClaim passes to this driver are identified by this apiVersion and kind; nothing else is accepted.
const (
	ConfigAPIVersion     = DriverName + "/v1alpha1"
	DeviceNodeConfigKind = "DeviceNodeConfig"
)

// maxID is the largest accepted uid or gid: chown(2) reads (uid_t)-1, 4294967295, as "leave unchanged", which would leave the node root-owned silently.
const maxID = math.MaxUint32 - 1

// maxFileMode is the largest accepted fileMode: permission bits only, so setuid, setgid and sticky are refused.
const maxFileMode = 0o777

// DeviceNodeConfig sets the owner and mode of every device node a device injects. A nil field keeps the host node's value.
type DeviceNodeConfig struct {
	UID      *uint32
	GID      *uint32
	FileMode *os.FileMode
}

// deviceNodeConfigJSON is the wire form. Numbers decode as int64 so an out-of-range value gets a range error, not a decoder one.
type deviceNodeConfigJSON struct {
	APIVersion string `json:"apiVersion"`
	Kind       string `json:"kind"`
	UID        *int64 `json:"uid"`
	GID        *int64 `json:"gid"`
	FileMode   *int64 `json:"fileMode"`
}

// DecodeDeviceNodeConfig strictly decodes one opaque parameters object: known apiVersion and kind, no unknown or duplicate fields (case-sensitive), uid and gid within 0-4294967294 (uint32 less chown's no-change value), fileMode within 0-0777.
func DecodeDeviceNodeConfig(raw []byte) (DeviceNodeConfig, error) {
	if len(raw) == 0 {
		return DeviceNodeConfig{}, errors.New("parameters are empty")
	}

	var w deviceNodeConfigJSON
	strict, err := kjson.UnmarshalStrict(raw, &w)
	if err != nil {
		return DeviceNodeConfig{}, fmt.Errorf("decode parameters: %w", err)
	}
	if len(strict) > 0 {
		return DeviceNodeConfig{}, fmt.Errorf("decode parameters: %w", errors.Join(strict...))
	}
	if w.APIVersion != ConfigAPIVersion {
		return DeviceNodeConfig{}, fmt.Errorf("apiVersion %q is not supported, want %q", w.APIVersion, ConfigAPIVersion)
	}
	if w.Kind != DeviceNodeConfigKind {
		return DeviceNodeConfig{}, fmt.Errorf("kind %q is not supported, want %q", w.Kind, DeviceNodeConfigKind)
	}

	var c DeviceNodeConfig
	for _, id := range []struct {
		name string
		in   *int64
		out  **uint32
	}{{"uid", w.UID, &c.UID}, {"gid", w.GID, &c.GID}} {
		if id.in == nil {
			continue
		}
		if *id.in < 0 || *id.in > maxID {
			return DeviceNodeConfig{}, fmt.Errorf("%s %d is outside 0-%d (4294967295 is chown's \"leave unchanged\")", id.name, *id.in, maxID)
		}
		*id.out = new(uint32(*id.in))
	}
	if w.FileMode != nil {
		if *w.FileMode < 0 || *w.FileMode > maxFileMode {
			return DeviceNodeConfig{}, fmt.Errorf("fileMode %d (%#o) is outside 0-0777: permission bits only, no setuid, setgid or sticky bit", *w.FileMode, *w.FileMode)
		}
		c.FileMode = new(os.FileMode(*w.FileMode))
	}
	return c, nil
}

// Overlay returns c with every field other sets replaced by other's value; c is not modified.
func (c DeviceNodeConfig) Overlay(other DeviceNodeConfig) DeviceNodeConfig {
	if other.UID != nil {
		c.UID = new(*other.UID)
	}
	if other.GID != nil {
		c.GID = new(*other.GID)
	}
	if other.FileMode != nil {
		c.FileMode = new(*other.FileMode)
	}
	return c
}

// String lists the fields that are set, fileMode in octal, e.g. "{uid: 1000, fileMode: 0660}".
func (c DeviceNodeConfig) String() string {
	var parts []string
	if c.UID != nil {
		parts = append(parts, fmt.Sprintf("uid: %d", *c.UID))
	}
	if c.GID != nil {
		parts = append(parts, fmt.Sprintf("gid: %d", *c.GID))
	}
	if c.FileMode != nil {
		parts = append(parts, fmt.Sprintf("fileMode: %#04o", uint32(*c.FileMode)))
	}
	return "{" + strings.Join(parts, ", ") + "}"
}
