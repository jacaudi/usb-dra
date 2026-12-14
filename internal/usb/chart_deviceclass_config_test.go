package usb

import (
	"fmt"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"

	corev1 "k8s.io/api/core/v1"
	resourceapi "k8s.io/api/resource/v1"
	"k8s.io/apimachinery/pkg/runtime"
	sigsyaml "sigs.k8s.io/yaml"
)

// renderedClassConfigs renders the chart and returns each DeviceClass's spec.config by class name.
func renderedClassConfigs(t *testing.T, extra ...string) map[string][]resourceapi.DeviceClassConfiguration {
	t.Helper()
	out := map[string][]resourceapi.DeviceClassConfiguration{}
	for _, d := range findKind(t, mustRender(t, "usb-dra", "kube-system", extra...), "DeviceClass") {
		var c resourceapi.DeviceClass
		if err := runtime.DefaultUnstructuredConverter.FromUnstructuredWithValidation(d.Object, &c, true); err != nil {
			t.Fatalf("decode DeviceClass %s: %v", d.GetName(), err)
		}
		out[c.Name] = c.Spec.Config
	}
	return out
}

// TestChartDeviceClassConfig: a class's config renders as one opaque entry for this driver that the driver's own decoder accepts, YAML octal included; a class without config renders none.
func TestChartDeviceClassConfig(t *testing.T) {
	const values = `deviceClasses:
  rak4631:
    vendor: "239a"
    products: ["8029"]
    config:
      uid: 1000
      gid: 4294967294
      fileMode: 0660
  rtl-sdr:
    vendor: "0bda"
    products: ["2838"]
  gps:
    vendor: "1546"
    products: ["01a8"]
    config:
      gid: 20
`
	got := renderedClassConfigs(t, valuesFile(t, values)...)

	if cfg := got["rtl-sdr.usb.jacaudi.dev"]; len(cfg) != 0 {
		t.Errorf("rtl-sdr has no config in values but renders %+v", cfg)
	}

	tests := []struct {
		class string
		want  DeviceNodeConfig
	}{
		{"rak4631.usb.jacaudi.dev", DeviceNodeConfig{UID: new(uint32(1000)), GID: new(uint32(4294967294)), FileMode: new(os.FileMode(0o660))}},
		{"gps.usb.jacaudi.dev", DeviceNodeConfig{GID: new(uint32(20))}},
	}
	for _, tt := range tests {
		t.Run(tt.class, func(t *testing.T) {
			cfg := got[tt.class]
			if len(cfg) != 1 || cfg[0].Opaque == nil {
				t.Fatalf("spec.config = %+v, want one opaque entry", cfg)
			}
			if cfg[0].Opaque.Driver != DriverName {
				t.Errorf("opaque.driver = %q, want %q", cfg[0].Opaque.Driver, DriverName)
			}
			params, err := DecodeDeviceNodeConfig(cfg[0].Opaque.Parameters.Raw)
			if err != nil {
				t.Fatalf("the driver rejects the rendered parameters %s: %v", cfg[0].Opaque.Parameters.Raw, err)
			}
			if !reflect.DeepEqual(params, tt.want) {
				t.Errorf("parameters = %s, want %s", params, tt.want)
			}
		})
	}
}

// TestChartDeviceClassConfigSchemaRejects: config values the driver would refuse at Prepare are refused at install instead. A valid config must render first, so a broken values file cannot make every case "reject".
func TestChartDeviceClassConfigSchemaRejects(t *testing.T) {
	const class = "deviceClasses: {gps: {vendor: \"1546\", products: [\"01a8\"], config: %s}}\n"
	render := func(config string) error {
		_, err := renderChart(t, "usb-dra", "kube-system", valuesFile(t, fmt.Sprintf(class, config))...)
		return err
	}
	if err := render("{uid: 1000, gid: 1000, fileMode: 0660}"); err != nil {
		t.Fatalf("a valid config must render: %v", err)
	}
	for _, config := range []string{
		"{}",
		"{user: 1000}",
		"{uid: -1}",
		"{uid: 4294967295}",
		"{gid: 4294967295}",
		"{gid: 1.5}",
		"{uid: \"1000\"}",
		"{fileMode: 512}",
		"{fileMode: 04755}",
		"{fileMode: \"0660\"}",
		"{apiVersion: usb.jacaudi.dev/v1alpha1}",
		"[{uid: 1000}]",
	} {
		t.Run(config, func(t *testing.T) {
			if err := render(config); err == nil {
				t.Errorf("config %s rendered, want a schema error", config)
			}
		})
	}
}

// TestExampleNonRootTTY keeps examples/nonroot-tty.yaml applicable: both objects decode strictly, the driver accepts the claim's parameters, the class exists in the example deployment, and the pod runs as the configured uid, uses the claim and checks its request's alias.
func TestExampleNonRootTTY(t *testing.T) {
	var claim resourceapi.ResourceClaim
	var pod corev1.Pod
	for _, doc := range readDocs(t, "../../examples/nonroot-tty.yaml") {
		var meta struct {
			Kind string `json:"kind"`
		}
		if err := sigsyaml.Unmarshal(doc, &meta); err != nil {
			t.Fatalf("decode kind: %v", err)
		}
		var into any
		switch meta.Kind {
		case "ResourceClaim":
			into = &claim
		case "Pod":
			into = &pod
		default:
			t.Fatalf("unexpected kind %q", meta.Kind)
		}
		if err := sigsyaml.UnmarshalStrict(doc, into); err != nil {
			t.Fatalf("decode %s: %v", meta.Kind, err)
		}
	}

	reqs := claim.Spec.Devices.Requests
	if len(reqs) != 1 || reqs[0].Exactly == nil {
		t.Fatalf("claim requests = %+v, want one exactly request", reqs)
	}
	request := reqs[0].Name
	if _, ok := renderedDeviceClasses(t, "-f", exampleValues)[reqs[0].Exactly.DeviceClassName]; !ok {
		t.Errorf("claim asks for %q, which examples/values.yaml does not create", reqs[0].Exactly.DeviceClassName)
	}

	cfg := claim.Spec.Devices.Config
	if len(cfg) != 1 || cfg[0].Opaque == nil || cfg[0].Opaque.Driver != DriverName || !slices.Equal(cfg[0].Requests, []string{request}) {
		t.Fatalf("claim config = %+v, want one opaque %s entry for request %q", cfg, DriverName, request)
	}
	params, err := DecodeDeviceNodeConfig(cfg[0].Opaque.Parameters.Raw)
	if err != nil {
		t.Fatalf("the driver rejects the example parameters: %v", err)
	}
	if want := "{uid: 1000, gid: 1000, fileMode: 0660}"; params.String() != want {
		t.Errorf("parameters = %s, want %s", params, want)
	}

	sc := pod.Spec.SecurityContext
	if sc == nil || sc.RunAsUser == nil || *sc.RunAsUser != 1000 {
		t.Errorf("pod securityContext = %+v, want runAsUser 1000", sc)
	}
	if rc := pod.Spec.ResourceClaims; len(rc) != 1 || rc[0].ResourceClaimName == nil || *rc[0].ResourceClaimName != claim.Name {
		t.Errorf("pod resourceClaims = %+v, want the claim %q", rc, claim.Name)
	}
	if c := pod.Spec.Containers; len(c) != 1 || len(c[0].Resources.Claims) != 1 ||
		!strings.Contains(strings.Join(c[0].Command, " "), "/dev/dra/"+request+"/tty0") {
		t.Errorf("pod container must use the claim and check /dev/dra/%s/tty0: %+v", request, c)
	}
}
