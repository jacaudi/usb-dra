package usb

import (
	"os"
	"reflect"
	"strings"
	"testing"

	sigsyaml "sigs.k8s.io/yaml"
)

const testHeader = `"apiVersion":"usb.jacaudi.dev/v1alpha1","kind":"DeviceNodeConfig"`

func TestDecodeDeviceNodeConfig(t *testing.T) {
	tests := []struct {
		name    string
		raw     string
		want    DeviceNodeConfig
		wantErr string // substring of the error; "" means success
	}{
		{
			name: "all fields",
			raw:  `{` + testHeader + `,"uid":1000,"gid":1000,"fileMode":432}`,
			want: DeviceNodeConfig{UID: new(uint32(1000)), GID: new(uint32(1000)), FileMode: new(os.FileMode(0o660))},
		},
		{name: "only gid", raw: `{` + testHeader + `,"gid":20}`, want: DeviceNodeConfig{GID: new(uint32(20))}},
		{name: "header only is a no-op", raw: `{` + testHeader + `}`},
		{name: "null leaves a field unset", raw: `{` + testHeader + `,"uid":null}`},
		{
			name: "range edges",
			raw:  `{` + testHeader + `,"uid":0,"gid":4294967294,"fileMode":511}`,
			want: DeviceNodeConfig{UID: new(uint32(0)), GID: new(uint32(4294967294)), FileMode: new(os.FileMode(0o777))},
		},
		{name: "fileMode 0", raw: `{` + testHeader + `,"fileMode":0}`, want: DeviceNodeConfig{FileMode: new(os.FileMode(0))}},

		{name: "empty parameters", raw: ``, wantErr: "empty"},
		{name: "not an object", raw: `[]`, wantErr: "decode"},
		{name: "missing apiVersion", raw: `{"kind":"DeviceNodeConfig"}`, wantErr: `apiVersion ""`},
		{name: "unknown apiVersion", raw: `{"apiVersion":"usb.jacaudi.dev/v1","kind":"DeviceNodeConfig"}`, wantErr: `apiVersion "usb.jacaudi.dev/v1"`},
		{name: "unknown kind", raw: `{"apiVersion":"usb.jacaudi.dev/v1alpha1","kind":"GpuConfig"}`, wantErr: `kind "GpuConfig"`},
		{name: "unknown field", raw: `{` + testHeader + `,"user":1000}`, wantErr: `unknown field "user"`},
		{name: "field names are case-sensitive", raw: `{` + testHeader + `,"UID":1000}`, wantErr: `unknown field "UID"`},
		{name: "duplicate field", raw: `{` + testHeader + `,"uid":1000,"uid":0}`, wantErr: `duplicate field "uid"`},
		{name: "negative uid", raw: `{` + testHeader + `,"uid":-1}`, wantErr: "uid -1 is outside 0-4294967294"},
		// chown(2) reads (uid_t)-1 as "leave unchanged", which would leave the node root-owned without a word.
		{name: "uid 4294967295 is chown's no-change value", raw: `{` + testHeader + `,"uid":4294967295}`, wantErr: "uid 4294967295 is outside 0-4294967294"},
		{name: "gid 4294967295 is chown's no-change value", raw: `{` + testHeader + `,"gid":4294967295}`, wantErr: "gid 4294967295 is outside 0-4294967294"},
		{name: "uid above uint32", raw: `{` + testHeader + `,"uid":4294967296}`, wantErr: "uid 4294967296 is outside 0-4294967294"},
		{name: "fractional uid", raw: `{` + testHeader + `,"uid":1000.5}`, wantErr: "decode"},
		{name: "string uid", raw: `{` + testHeader + `,"uid":"1000"}`, wantErr: "decode"},
		{name: "negative fileMode", raw: `{` + testHeader + `,"fileMode":-1}`, wantErr: "fileMode -1 (-01) is outside 0-0777"},
		{name: "fileMode with sticky bit", raw: `{` + testHeader + `,"fileMode":1023}`, wantErr: "fileMode 1023 (01777) is outside 0-0777"},
		{name: "fileMode with setgid", raw: `{` + testHeader + `,"fileMode":1512}`, wantErr: "fileMode 1512 (02750) is outside 0-0777"},
		{name: "fileMode with setuid", raw: `{` + testHeader + `,"fileMode":2541}`, wantErr: "fileMode 2541 (04755) is outside 0-0777"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := DecodeDeviceNodeConfig([]byte(tt.raw))
			if tt.wantErr != "" {
				if err == nil {
					t.Fatalf("got %+v, want an error containing %q", got, tt.wantErr)
				}
				if !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("error %q lacks %q", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("DecodeDeviceNodeConfig: %v", err)
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("got %s, want %s", got, tt.want)
			}
		})
	}
}

// TestDecodeDeviceNodeConfigYAMLOctal pins what a manifest author writes: Kubernetes parses YAML as YAML 1.1, where 0660 is octal, and stores parameters as JSON.
func TestDecodeDeviceNodeConfigYAMLOctal(t *testing.T) {
	raw, err := sigsyaml.YAMLToJSON([]byte("apiVersion: usb.jacaudi.dev/v1alpha1\nkind: DeviceNodeConfig\nfileMode: 0660\n"))
	if err != nil {
		t.Fatalf("YAMLToJSON: %v", err)
	}
	got, err := DecodeDeviceNodeConfig(raw)
	if err != nil {
		t.Fatalf("DecodeDeviceNodeConfig(%s): %v", raw, err)
	}
	if got.FileMode == nil || *got.FileMode != 0o660 {
		t.Fatalf("fileMode 0660 in YAML decoded to %s, want 0660", got)
	}
}

func TestDeviceNodeConfigOverlay(t *testing.T) {
	base := DeviceNodeConfig{UID: new(uint32(1)), GID: new(uint32(2)), FileMode: new(os.FileMode(0o600))}

	got := base.Overlay(DeviceNodeConfig{UID: new(uint32(1000))})
	want := DeviceNodeConfig{UID: new(uint32(1000)), GID: new(uint32(2)), FileMode: new(os.FileMode(0o600))}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Overlay = %s, want %s (an unset field keeps the earlier value)", got, want)
	}
	if *base.UID != 1 {
		t.Fatalf("Overlay modified its receiver: uid %d", *base.UID)
	}
	if !reflect.DeepEqual(base.Overlay(DeviceNodeConfig{}), base) {
		t.Fatal("overlaying an empty config changed the result")
	}
}

func TestDeviceNodeConfigString(t *testing.T) {
	tests := []struct {
		c    DeviceNodeConfig
		want string
	}{
		{DeviceNodeConfig{}, "{}"},
		{DeviceNodeConfig{UID: new(uint32(1000)), GID: new(uint32(20)), FileMode: new(os.FileMode(0o660))}, "{uid: 1000, gid: 20, fileMode: 0660}"},
	}
	for _, tt := range tests {
		if got := tt.c.String(); got != tt.want {
			t.Errorf("String() = %q, want %q", got, tt.want)
		}
	}
}
