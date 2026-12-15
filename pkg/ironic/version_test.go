package ironic

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	metal3api "github.com/metal3-io/ironic-standalone-operator/api/v1alpha1"
)

func TestWithIronicOverrides(t *testing.T) {
	testCases := []struct {
		Scenario string

		DefaultIronicImages  metal3api.Images
		DefaultIronicVersion string
		DefaultDatabaseImage string
		Ironic               metal3api.Ironic

		Expected    VersionInfo
		ExpectError string
	}{
		{
			Scenario: "only defaults",

			Expected: VersionInfo{
				// NOTE(dtantsur): this value will change on stable branches
				InstalledVersion:       metal3api.Version400,
				IronicImage:            "quay.io/metal3-io/ironic:release-40.0",
				KeepalivedImage:        "quay.io/metal3-io/keepalived:latest",
				RamdiskDownloaderImage: "quay.io/metal3-io/ironic-ipa-downloader:latest",
			},
		},
		{
			Scenario: "explicit overrides",

			Ironic: metal3api.Ironic{
				Spec: metal3api.IronicSpec{
					Images: metal3api.Images{
						DeployRamdiskBranch:     "stable/x.y",
						DeployRamdiskDownloader: "myorg/ramdisk-downloader:tag",
						Ironic:                  "myorg/ironic:tag",
						Keepalived:              "myorg/keepalived:tag",
					},
				},
			},

			Expected: VersionInfo{
				AgentBranch: "stable/x.y",
				// NOTE(dtantsur): this value will change on stable branches
				InstalledVersion:       metal3api.Version400,
				IronicImage:            "myorg/ironic:tag",
				KeepalivedImage:        "myorg/keepalived:tag",
				RamdiskDownloaderImage: "myorg/ramdisk-downloader:tag",
			},
		},
		{
			Scenario: "explicit latest",

			Ironic: metal3api.Ironic{
				Spec: metal3api.IronicSpec{
					Version: "latest",
				},
			},

			Expected: VersionInfo{
				InstalledVersion:       metal3api.VersionLatest,
				IronicImage:            "quay.io/metal3-io/ironic:latest",
				KeepalivedImage:        "quay.io/metal3-io/keepalived:latest",
				RamdiskDownloaderImage: "quay.io/metal3-io/ironic-ipa-downloader:latest",
			},
		},
		{
			Scenario: "latest version",

			Ironic: metal3api.Ironic{
				Spec: metal3api.IronicSpec{
					Version: "40.0",
				},
			},

			Expected: VersionInfo{
				InstalledVersion:       metal3api.Version400,
				IronicImage:            "quay.io/metal3-io/ironic:release-40.0",
				KeepalivedImage:        "quay.io/metal3-io/keepalived:latest",
				RamdiskDownloaderImage: "quay.io/metal3-io/ironic-ipa-downloader:latest",
			},
		},
		{
			Scenario: "older version",

			Ironic: metal3api.Ironic{
				Spec: metal3api.IronicSpec{
					Version: "38.0",
				},
			},

			Expected: VersionInfo{
				InstalledVersion:       metal3api.Version380,
				IronicImage:            "quay.io/metal3-io/ironic:release-38.0",
				KeepalivedImage:        "quay.io/metal3-io/keepalived:latest",
				RamdiskDownloaderImage: "quay.io/metal3-io/ironic-ipa-downloader:latest",
			},
		},
		{
			Scenario: "invalid version",

			Ironic: metal3api.Ironic{
				Spec: metal3api.IronicSpec{
					Version: "42",
				},
			},

			ExpectError: "invalid version 42",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.Scenario, func(t *testing.T) {
			defaults, err := NewVersionInfo(tc.DefaultIronicImages, tc.DefaultIronicVersion)
			require.NoError(t, err)
			result, err := defaults.WithIronicOverrides(&tc.Ironic)
			if tc.ExpectError != "" {
				assert.ErrorContains(t, err, tc.ExpectError)
			} else {
				require.NoError(t, err)
				assert.Equal(t, tc.Expected, result)
			}
		})
	}
}

func TestPrometheusExporterVersionCheck(t *testing.T) {
	testCases := []struct {
		name          string
		version       metal3api.Version
		enabled       bool
		expectedError string
	}{
		{
			name:          "PrometheusExporter with version 40.0",
			version:       metal3api.Version400,
			enabled:       true,
			expectedError: "",
		},
		{
			name:          "PrometheusExporter with version 38.0",
			version:       metal3api.Version380,
			enabled:       true,
			expectedError: "",
		},
		{
			name:          "PrometheusExporter with version 39.0",
			version:       metal3api.Version390,
			enabled:       true,
			expectedError: "",
		},
		{
			name:          "PrometheusExporter with latest version",
			version:       metal3api.VersionLatest,
			enabled:       true,
			expectedError: "",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			var prometheusExporter *metal3api.PrometheusExporter
			if tc.enabled {
				prometheusExporter = &metal3api.PrometheusExporter{
					Enabled: tc.enabled,
				}
			}

			ironic := &metal3api.Ironic{
				ObjectMeta: metav1.ObjectMeta{
					Name:      "test-ironic",
					Namespace: "test",
				},
				Spec: metal3api.IronicSpec{
					PrometheusExporter: prometheusExporter,
				},
			}

			resources := Resources{
				Ironic: ironic,
			}

			err := CheckVersion(resources, tc.version)
			if tc.expectedError != "" {
				require.Error(t, err)
				assert.Contains(t, err.Error(), tc.expectedError)
			} else {
				assert.NoError(t, err)
			}
		})
	}
}

func TestNetworkingServiceVersionCheck(t *testing.T) {
	testCases := []struct {
		name          string
		networking    *metal3api.NetworkingService
		expectedError string
	}{
		{
			name: "no networking service",
		},
		{
			name: "disabled networking service",
			networking: &metal3api.NetworkingService{
				ProviderNetworks: []metal3api.ProviderNetworkConfig{
					{Type: metal3api.ProviderNetworkCleaning, Mode: metal3api.SwitchportModeHybrid, NativeVLAN: 100, AllowedVLANs: []string{"200"}, MTU: 9000},
				},
			},
		},
		{
			name: "access and trunk without MTU",
			networking: &metal3api.NetworkingService{
				Enabled: true,
				ProviderNetworks: []metal3api.ProviderNetworkConfig{
					{Type: metal3api.ProviderNetworkIdle, Mode: metal3api.SwitchportModeAccess, NativeVLAN: 100},
					{Type: metal3api.ProviderNetworkCleaning, Mode: metal3api.SwitchportModeTrunk, NativeVLAN: 100, AllowedVLANs: []string{"200"}},
				},
			},
		},
		{
			name: "MTU",
			networking: &metal3api.NetworkingService{
				Enabled: true,
				ProviderNetworks: []metal3api.ProviderNetworkConfig{
					{Type: metal3api.ProviderNetworkIdle, Mode: metal3api.SwitchportModeAccess, NativeVLAN: 100, MTU: 1500},
				},
			},
			expectedError: "networkingService.providerNetworks[0].mtu requires Ironic 40.0 or newer",
		},
		{
			name: "hybrid mode",
			networking: &metal3api.NetworkingService{
				Enabled: true,
				ProviderNetworks: []metal3api.ProviderNetworkConfig{
					{Type: metal3api.ProviderNetworkIdle, Mode: metal3api.SwitchportModeAccess, NativeVLAN: 100},
					{Type: metal3api.ProviderNetworkCleaning, Mode: metal3api.SwitchportModeHybrid, NativeVLAN: 100, AllowedVLANs: []string{"200"}},
				},
			},
			expectedError: "networkingService.providerNetworks[1].mode hybrid requires Ironic 40.0 or newer",
		},
	}
	versions := []struct {
		version     metal3api.Version
		supportsNew bool
	}{
		{version: metal3api.Version380},
		{version: metal3api.Version390},
		{version: metal3api.Version400, supportsNew: true},
		{version: metal3api.VersionLatest, supportsNew: true},
	}

	for _, tc := range testCases {
		for _, v := range versions {
			t.Run(tc.name+"/"+v.version.String(), func(t *testing.T) {
				resources := Resources{
					Ironic: &metal3api.Ironic{Spec: metal3api.IronicSpec{NetworkingService: tc.networking}},
				}
				err := CheckVersion(resources, v.version)
				if tc.expectedError != "" && !v.supportsNew {
					require.EqualError(t, err, tc.expectedError)
				} else {
					require.NoError(t, err)
				}
			})
		}
	}
}
