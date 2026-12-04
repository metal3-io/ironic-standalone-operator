package ironic

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/utils/ptr"

	metal3api "github.com/metal3-io/ironic-standalone-operator/api/v1alpha1"
)

func TestValidateIronic(t *testing.T) {
	testCases := []struct {
		Scenario string

		Ironic        metal3api.IronicSpec
		OldIronic     *metal3api.IronicSpec
		ExpectedError string
	}{
		{
			Scenario: "empty",
		},
		{
			Scenario: "with database",
			Ironic: metal3api.IronicSpec{
				Database: &metal3api.Database{
					CredentialsName: "test",
					Host:            "example.com",
					Name:            "ironic",
				},
			},
		},
		{
			Scenario: "adding database",
			Ironic: metal3api.IronicSpec{
				Database: &metal3api.Database{
					CredentialsName: "test",
					Host:            "example.com",
					Name:            "ironic",
				},
			},
			OldIronic: &metal3api.IronicSpec{},
		},
		{
			Scenario: "removing database",
			Ironic:   metal3api.IronicSpec{},
			OldIronic: &metal3api.IronicSpec{
				Database: &metal3api.Database{
					CredentialsName: "test",
					Host:            "example.com",
					Name:            "ironic",
				},
			},
		},
		{
			Scenario: "with ipAddress",
			Ironic: metal3api.IronicSpec{
				Networking: metal3api.Networking{
					IPAddress: "192.168.0.2",
				},
			},
		},
		{
			Scenario: "with ipAddress-v6",
			Ironic: metal3api.IronicSpec{
				Networking: metal3api.Networking{
					IPAddress: "2001:db8::2",
				},
			},
		},
		{
			Scenario: "bad ipAddress",
			Ironic: metal3api.IronicSpec{
				Networking: metal3api.Networking{
					IPAddress: "banana",
				},
			},
			ExpectedError: "banana is not a valid IP address",
		},
		{
			Scenario: "bad externalIP",
			Ironic: metal3api.IronicSpec{
				Networking: metal3api.Networking{
					ExternalIP: "banana",
				},
			},
			ExpectedError: "banana is not a valid IP address",
		},
		{
			Scenario: "with ingress",
			Ironic: metal3api.IronicSpec{
				Networking: metal3api.Networking{
					Ingress: &metal3api.Ingress{
						Host: "ironic.example.com",
					},
				},
			},
		},
		{
			Scenario: "ingress and externalIP configured simultaneously",
			Ironic: metal3api.IronicSpec{
				Networking: metal3api.Networking{
					ExternalIP: "192.168.0.2",
					Ingress: &metal3api.Ingress{
						Host: "ironic.example.com",
					},
				},
			},
			ExpectedError: "networking.externalIP cannot be set together with networking.ingress or networking.externalCallbackURL or networking.imageServerExternalURL",
		},
		{
			Scenario: "externalCallbackURL and externalIP configured simultaneously",
			Ironic: metal3api.IronicSpec{
				Networking: metal3api.Networking{
					ExternalIP:          "192.168.0.2",
					ExternalCallbackURL: "https://ironic.example.com",
				},
			},
			ExpectedError: "networking.externalIP cannot be set together with networking.ingress or networking.externalCallbackURL or networking.imageServerExternalURL",
		},
		{
			Scenario: "imageServerExternalURL and externalIP configured simultaneously",
			Ironic: metal3api.IronicSpec{
				Networking: metal3api.Networking{
					ExternalIP:             "192.168.0.2",
					ImageServerExternalURL: "https://image.example.com",
				},
			},
			ExpectedError: "networking.externalIP cannot be set together with networking.ingress or networking.externalCallbackURL or networking.imageServerExternalURL",
		},
		{
			Scenario: "DHCP configured and host networking disabled",
			Ironic: metal3api.IronicSpec{
				Networking: metal3api.Networking{
					DisableHostNetwork: true,
					DHCP:               &metal3api.DHCP{DNSAddress: "1.1.1.1"},
				},
			},
			ExpectedError: "networking.disableHostNetwork cannot be set to true together with networking.bindInterface or networking.dhcp or networking.interface or networking.ipAddress or networking.macAddresses or networking.keepalived",
		},
		{
			Scenario: "ingress is configured and externalCallbackURL is configured",
			Ironic: metal3api.IronicSpec{
				Networking: metal3api.Networking{
					Ingress: &metal3api.Ingress{
						Host: "ironic.example.com",
					},
					ExternalCallbackURL: "http://ironic.example.com",
				},
			},
		},
		{
			Scenario: "ingress is configured and imageServerExternalURL is configured",
			Ironic: metal3api.IronicSpec{
				Networking: metal3api.Networking{
					Ingress: &metal3api.Ingress{
						Host: "ironic.example.com",
					},
					ImageServerExternalURL: "http://image.example.com",
				},
			},
		},
		{
			Scenario: "ingress is not configured and imageServerExternalURL is configured",
			Ironic: metal3api.IronicSpec{
				Networking: metal3api.Networking{
					ImageServerExternalURL: "http://image.example.com",
				},
			},
			ExpectedError: "when networking.ingress is not set, networking.externalCallbackURL and networking.imageServerExternalURL must be set together",
		},
		{
			Scenario: "ingress is not configured and externalCallbackURL is configured",
			Ironic: metal3api.IronicSpec{
				Networking: metal3api.Networking{
					ExternalCallbackURL: "http://ironic.example.com",
				},
			},
			ExpectedError: "when networking.ingress is not set, networking.externalCallbackURL and networking.imageServerExternalURL must be set together",
		},
		{
			Scenario: "HA needs database",
			Ironic: metal3api.IronicSpec{
				HighAvailability: true,
			},
			ExpectedError: "database is required",
		},
		{
			Scenario: "no ipAddress with HA",
			Ironic: metal3api.IronicSpec{
				Database: &metal3api.Database{
					CredentialsName: "test",
					Host:            "example.com",
					Name:            "ironic",
				},
				Networking: metal3api.Networking{
					IPAddress: "192.168.0.1",
				},
				HighAvailability: true,
			},
			ExpectedError: "ipAddress makes no sense",
		},
		{
			Scenario: "HA disabled",
			Ironic: metal3api.IronicSpec{
				Database: &metal3api.Database{
					CredentialsName: "test",
					Host:            "example.com",
					Name:            "ironic",
				},
				HighAvailability: true,
			},
			ExpectedError: "highly available architecture is disabled",
		},
		{
			Scenario: "no DHCP with HA",
			Ironic: metal3api.IronicSpec{
				Database: &metal3api.Database{
					CredentialsName: "test",
					Host:            "example.com",
					Name:            "ironic",
				},
				HighAvailability: true,
				Networking: metal3api.Networking{
					DHCP: &metal3api.DHCP{},
				},
			},
			ExpectedError: "DHCP support is not implemented",
		},
		{
			Scenario: "With Keepalived, no DHCP",
			Ironic: metal3api.IronicSpec{
				Networking: metal3api.Networking{
					Interface:        "eth0",
					IPAddress:        "192.0.2.2",
					IPAddressManager: metal3api.IPAddressManagerKeepalived,
				},
			},
		},
		{
			Scenario: "With Keepalived and DHCP",
			Ironic: metal3api.IronicSpec{
				Networking: metal3api.Networking{
					DHCP: &metal3api.DHCP{
						NetworkCIDR: "192.0.2.1/24",
						RangeBegin:  "192.0.2.10",
						RangeEnd:    "192.0.2.200",
					},
					Interface:        "eth0",
					IPAddress:        "192.0.2.2",
					IPAddressManager: metal3api.IPAddressManagerKeepalived,
				},
			},
		},
		{
			Scenario: "Keepalived requires Interface",
			Ironic: metal3api.IronicSpec{
				Networking: metal3api.Networking{
					IPAddress:        "192.0.2.2",
					IPAddressManager: metal3api.IPAddressManagerKeepalived,
				},
			},
			ExpectedError: "keepalived requires specifying both ipAddress and interface",
		},
		{
			Scenario: "Keepalived requires IPAddress",
			Ironic: metal3api.IronicSpec{
				Networking: metal3api.Networking{
					Interface:        "eth0",
					IPAddressManager: metal3api.IPAddressManagerKeepalived,
				},
			},
			ExpectedError: "keepalived requires specifying both ipAddress and interface",
		},
		{
			Scenario: "Keepalived exclusive with HA",
			Ironic: metal3api.IronicSpec{
				Database: &metal3api.Database{
					CredentialsName: "test",
					Host:            "example.com",
					Name:            "ironic",
				},
				HighAvailability: true,
				Networking: metal3api.Networking{
					Interface:        "eth0",
					IPAddress:        "192.0.2.2",
					IPAddressManager: metal3api.IPAddressManagerKeepalived,
				},
			},
			// NOTE(dtantsur): the expected error here is shadowed by the prior validation.
			// I'm keeping this test in place to ensure that *some* validation failure happens.
			ExpectedError: "ipAddress makes no sense with highly available architecture",
		},
		{
			Scenario: "valid Keepalived enabled without additional VIPs",
			Ironic: metal3api.IronicSpec{
				Networking: metal3api.Networking{
					Interface: "eth0",
					IPAddress: "192.0.2.2",
					Keepalived: &metal3api.KeepalivedConfig{
						Enabled: true,
					},
				},
			},
		},
		{
			Scenario: "valid Keepalived enabled with additional VIPs",
			Ironic: metal3api.IronicSpec{
				Networking: metal3api.Networking{
					Interface: "eth0",
					IPAddress: "192.0.2.2",
					Keepalived: &metal3api.KeepalivedConfig{
						Enabled: true,
						AdditionalVIPs: []metal3api.KeepalivedIP{
							{IPAddress: "192.168.1.50", Interface: "eth1"},
						},
					},
				},
			},
		},
		{
			Scenario: "Keepalived and ipAddressManager are mutually exclusive",
			Ironic: metal3api.IronicSpec{
				Networking: metal3api.Networking{
					Interface:        "eth0",
					IPAddress:        "192.0.2.2",
					IPAddressManager: metal3api.IPAddressManagerKeepalived,
					Keepalived: &metal3api.KeepalivedConfig{
						Enabled: true,
					},
				},
			},
			ExpectedError: "keepalived and ipAddressManager cannot be used together",
		},
		{
			Scenario: "Keepalived incompatible with HA",
			Ironic: metal3api.IronicSpec{
				Database: &metal3api.Database{
					CredentialsName: "test",
					Host:            "example.com",
					Name:            "ironic",
				},
				HighAvailability: true,
				Networking: metal3api.Networking{
					Interface: "eth0",
					IPAddress: "192.0.2.2",
					Keepalived: &metal3api.KeepalivedConfig{
						Enabled: true,
					},
				},
			},
			ExpectedError: "ipAddress makes no sense with highly available architecture",
		},
		{
			Scenario: "Keepalived incompatible with HA - no ipAddress",
			Ironic: metal3api.IronicSpec{
				Database: &metal3api.Database{
					CredentialsName: "test",
					Host:            "example.com",
					Name:            "ironic",
				},
				HighAvailability: true,
				Networking: metal3api.Networking{
					Keepalived: &metal3api.KeepalivedConfig{
						Enabled: true,
					},
				},
			},
			ExpectedError: "keepalived is not compatible with the highly available architecture",
		},
		{
			Scenario: "Keepalived requires ipAddress",
			Ironic: metal3api.IronicSpec{
				Networking: metal3api.Networking{
					Interface: "eth0",
					Keepalived: &metal3api.KeepalivedConfig{
						Enabled: true,
					},
				},
			},
			ExpectedError: "keepalived requires specifying both ipAddress and interface",
		},
		{
			Scenario: "Keepalived requires interface",
			Ironic: metal3api.IronicSpec{
				Networking: metal3api.Networking{
					IPAddress: "192.0.2.2",
					Keepalived: &metal3api.KeepalivedConfig{
						Enabled: true,
					},
				},
			},
			ExpectedError: "keepalived requires specifying both ipAddress and interface",
		},
		{
			Scenario: "Keepalived additionalVIPs entry missing ipAddress",
			Ironic: metal3api.IronicSpec{
				Networking: metal3api.Networking{
					Interface: "eth0",
					IPAddress: "192.0.2.2",
					Keepalived: &metal3api.KeepalivedConfig{
						Enabled: true,
						AdditionalVIPs: []metal3api.KeepalivedIP{
							{Interface: "eth1"},
						},
					},
				},
			},
			ExpectedError: "networking.keepalived.additionalVIPs[0]: ipAddress is required",
		},
		{
			Scenario: "Keepalived additionalVIPs entry with invalid IP",
			Ironic: metal3api.IronicSpec{
				Networking: metal3api.Networking{
					Interface: "eth0",
					IPAddress: "192.0.2.2",
					Keepalived: &metal3api.KeepalivedConfig{
						Enabled: true,
						AdditionalVIPs: []metal3api.KeepalivedIP{
							{IPAddress: "not-an-ip", Interface: "eth1"},
						},
					},
				},
			},
			ExpectedError: "networking.keepalived.additionalVIPs[0]: not-an-ip is not a valid IP address",
		},
		{
			Scenario: "Keepalived additionalVIPs entry missing interface",
			Ironic: metal3api.IronicSpec{
				Networking: metal3api.Networking{
					Interface: "eth0",
					IPAddress: "192.0.2.2",
					Keepalived: &metal3api.KeepalivedConfig{
						Enabled: true,
						AdditionalVIPs: []metal3api.KeepalivedIP{
							{IPAddress: "192.168.1.50"},
						},
					},
				},
			},
			ExpectedError: "networking.keepalived.additionalVIPs[0]: interface is required",
		},

		{
			Scenario: "with version",
			Ironic: metal3api.IronicSpec{
				Version: "40.0",
			},
		},
		{
			Scenario: "with invalid version",
			Ironic: metal3api.IronicSpec{
				Version: "banana",
			},
			ExpectedError: "invalid version banana, expected MAJOR.MINOR",
		},
		{
			Scenario: "with unsupported version",
			Ironic: metal3api.IronicSpec{
				Version: "42.42",
			},
			ExpectedError: "version 42.42 is not supported, supported versions are 38.0, 39.0, 40.0, latest",
		},
		{
			Scenario: "change existing database config",
			Ironic: metal3api.IronicSpec{
				Database: &metal3api.Database{
					CredentialsName: "newtest",
					Host:            "newexample.com",
					Name:            "newironic",
				},
			},
			OldIronic: &metal3api.IronicSpec{
				Database: &metal3api.Database{
					CredentialsName: "oldtest",
					Host:            "oldexample.com",
					Name:            "oldironic",
				},
			},
			ExpectedError: "cannot change to a new database",
		},
		{
			Scenario: "incomplete database config",
			Ironic: metal3api.IronicSpec{
				Database: &metal3api.Database{
					CredentialsName: "test",
					Host:            "example.com",
				},
			},
			ExpectedError: "credentialsName, host and name are required on database",
		},
		{
			Scenario: "configure RPC when HA is disabled",
			Ironic: metal3api.IronicSpec{
				TLS: metal3api.TLS{
					InsecureRPC: func() *bool { b := true; return &b }(),
				},
				HighAvailability: false,
			},
			ExpectedError: "insecureRPC makes no sense without highAvailability",
		},
		{
			Scenario: "DHCP without networking identity",
			Ironic: metal3api.IronicSpec{
				Networking: metal3api.Networking{
					DHCP: &metal3api.DHCP{
						NetworkCIDR: "192.168.1.0/24",
						RangeBegin:  "192.168.1.10",
						RangeEnd:    "192.168.1.100",
					},
				},
			},
			ExpectedError: "networking: at least one of ipAddress, interface or macAddresses is required when DHCP is used",
		},
		{
			Scenario: "serveDNS and dnsAddress configured simultaneously",
			Ironic: metal3api.IronicSpec{
				Networking: metal3api.Networking{
					Interface: "eth0",
					DHCP: &metal3api.DHCP{
						NetworkCIDR: "192.168.1.0/24",
						RangeBegin:  "192.168.1.10",
						RangeEnd:    "192.168.1.100",
						ServeDNS:    true,
						DNSAddress:  "8.8.8.8",
					},
				},
			},
			ExpectedError: "networking.dhcp.dnsAddress cannot set together with serveDNS",
		},
		{
			Scenario: "DHCP rangeBegin outside CDIR",
			Ironic: metal3api.IronicSpec{
				Networking: metal3api.Networking{
					Interface: "eth0",
					DHCP: &metal3api.DHCP{
						NetworkCIDR: "192.168.1.0/24",
						RangeBegin:  "10.0.0.10",
						RangeEnd:    "192.168.1.100",
					},
				},
			},
			ExpectedError: "10.0.0.10 is not in networking.dhcp.networkCIDR",
		},
		{
			Scenario: "Provisioning IP address not in the CIDR",
			Ironic: metal3api.IronicSpec{
				Networking: metal3api.Networking{
					IPAddress: "10.0.0.10",
					DHCP: &metal3api.DHCP{
						NetworkCIDR: "192.168.1.0/24",
						RangeBegin:  "192.168.1.10",
						RangeEnd:    "192.168.1.100",
					},
				},
			},
			ExpectedError: "networking.dhcp.networkCIDR must contain networking.ipAddress",
		},
		{
			Scenario: "invalid IP provided for dnsAddress",
			Ironic: metal3api.IronicSpec{
				Networking: metal3api.Networking{
					Interface: "eth0",
					DHCP: &metal3api.DHCP{
						NetworkCIDR: "192.168.1.0/24",
						RangeBegin:  "192.168.1.10",
						RangeEnd:    "192.168.1.100",
						DNSAddress:  "not-an-ip",
					},
				},
			},
			ExpectedError: "not-an-ip is not a valid IP address",
		},
		{
			Scenario: "extra ranges: main range plus relayed subnets (provIP not in extras)",
			Ironic: metal3api.IronicSpec{
				Networking: metal3api.Networking{
					IPAddress: "10.0.0.1",
					Interface: "eth0",
					DHCP: &metal3api.DHCP{
						NetworkCIDR: "10.0.0.0/24",
						RangeBegin:  "10.0.0.10",
						RangeEnd:    "10.0.0.100",
						ExtraRanges: []metal3api.DHCPRange{
							{
								NetworkCIDR:    "192.168.1.0/24",
								RangeBegin:     "192.168.1.10",
								RangeEnd:       "192.168.1.100",
								GatewayAddress: "192.168.1.1",
							},
							{
								NetworkCIDR:    "192.168.2.0/24",
								RangeBegin:     "192.168.2.10",
								RangeEnd:       "192.168.2.100",
								GatewayAddress: "192.168.2.1",
							},
						},
					},
				},
			},
		},
		{
			Scenario: "extra ranges: IPv6",
			Ironic: metal3api.IronicSpec{
				Networking: metal3api.Networking{
					IPAddress: "fd69:158d:692a::1",
					Interface: "eth0",
					DHCP: &metal3api.DHCP{
						NetworkCIDR: "fd69:158d:692a::/64",
						RangeBegin:  "fd69:158d:692a::3000",
						RangeEnd:    "fd69:158d:692a::3fff",
						ExtraRanges: []metal3api.DHCPRange{
							{
								NetworkCIDR: "fd69:158d:692a:1::/64",
								RangeBegin:  "fd69:158d:692a:1::3000",
								RangeEnd:    "fd69:158d:692a:1::3fff",
							},
							{
								NetworkCIDR: "fd69:158d:692a:2::/64",
								RangeBegin:  "fd69:158d:692a:2::3000",
								RangeEnd:    "fd69:158d:692a:2::3fff",
							},
						},
					},
				},
			},
		},
		{
			Scenario: "extra ranges: without a main range is allowed (relay-only)",
			Ironic: metal3api.IronicSpec{
				Networking: metal3api.Networking{
					IPAddress: "10.0.0.1",
					Interface: "eth0",
					DHCP: &metal3api.DHCP{
						ExtraRanges: []metal3api.DHCPRange{
							{NetworkCIDR: "192.168.1.0/24", RangeBegin: "192.168.1.10", RangeEnd: "192.168.1.100"},
						},
					},
				},
			},
		},
		{
			Scenario: "extra ranges: partial main range (networkCIDR only) is rejected",
			Ironic: metal3api.IronicSpec{
				Networking: metal3api.Networking{
					IPAddress: "10.0.0.1",
					Interface: "eth0",
					DHCP: &metal3api.DHCP{
						NetworkCIDR: "10.0.0.0/24",
						ExtraRanges: []metal3api.DHCPRange{
							{NetworkCIDR: "192.168.1.0/24", RangeBegin: "192.168.1.10", RangeEnd: "192.168.1.100"},
						},
					},
				},
			},
			ExpectedError: "networkCIDR, rangeBegin and rangeEnd must be set together",
		},
		{
			Scenario: "extra ranges: rangeBegin outside CIDR",
			Ironic: metal3api.IronicSpec{
				Networking: metal3api.Networking{
					IPAddress: "10.0.0.1",
					Interface: "eth0",
					DHCP: &metal3api.DHCP{
						NetworkCIDR: "10.0.0.0/24",
						RangeBegin:  "10.0.0.10",
						RangeEnd:    "10.0.0.100",
						ExtraRanges: []metal3api.DHCPRange{
							{NetworkCIDR: "172.16.0.0/24", RangeBegin: "192.168.1.10", RangeEnd: "172.16.0.100"},
						},
					},
				},
			},
			ExpectedError: "extraRanges[0].rangeBegin",
		},
		{
			Scenario: "extra ranges: per-range gatewayAddress outside its CIDR is rejected",
			Ironic: metal3api.IronicSpec{
				Networking: metal3api.Networking{
					IPAddress: "10.0.0.1",
					Interface: "eth0",
					DHCP: &metal3api.DHCP{
						NetworkCIDR: "10.0.0.0/24",
						RangeBegin:  "10.0.0.10",
						RangeEnd:    "10.0.0.100",
						ExtraRanges: []metal3api.DHCPRange{
							{NetworkCIDR: "192.168.141.0/27", RangeBegin: "192.168.141.2", RangeEnd: "192.168.141.29", GatewayAddress: "10.0.0.1"},
						},
					},
				},
			},
			ExpectedError: "extraRanges[0].gatewayAddress",
		},
		{
			Scenario: "extra ranges: provIP outside the main CIDR is still rejected",
			Ironic: metal3api.IronicSpec{
				Networking: metal3api.Networking{
					IPAddress: "192.168.140.100",
					Interface: "eth0",
					DHCP: &metal3api.DHCP{
						NetworkCIDR: "192.168.14.0/24",
						RangeBegin:  "192.168.14.101",
						RangeEnd:    "192.168.14.250",
						ExtraRanges: []metal3api.DHCPRange{
							{NetworkCIDR: "192.168.141.0/27", RangeBegin: "192.168.141.2", RangeEnd: "192.168.141.29"},
						},
					},
				},
			},
			ExpectedError: "networking.dhcp.networkCIDR must contain networking.ipAddress",
		},
		{
			Scenario: "DHCP with no ranges at all",
			Ironic: metal3api.IronicSpec{
				Networking: metal3api.Networking{
					Interface: "eth0",
					DHCP:      &metal3api.DHCP{},
				},
			},
			ExpectedError: "networkCIDR, rangeBegin and rangeEnd are required unless extraRanges is set",
		},
		{
			Scenario: "reversed main range is rejected",
			Ironic: metal3api.IronicSpec{
				Networking: metal3api.Networking{
					IPAddress: "192.168.1.1",
					Interface: "eth0",
					DHCP: &metal3api.DHCP{
						NetworkCIDR: "192.168.1.0/24",
						RangeBegin:  "192.168.1.200",
						RangeEnd:    "192.168.1.10",
					},
				},
			},
			ExpectedError: "rangeBegin must not be after rangeEnd",
		},
		{
			Scenario: "extra ranges: reversed range is rejected",
			Ironic: metal3api.IronicSpec{
				Networking: metal3api.Networking{
					IPAddress: "10.0.0.1",
					Interface: "eth0",
					DHCP: &metal3api.DHCP{
						NetworkCIDR: "10.0.0.0/24",
						RangeBegin:  "10.0.0.10",
						RangeEnd:    "10.0.0.100",
						ExtraRanges: []metal3api.DHCPRange{
							{NetworkCIDR: "192.168.1.0/24", RangeBegin: "192.168.1.200", RangeEnd: "192.168.1.10"},
						},
					},
				},
			},
			ExpectedError: "extraRanges[0]: rangeBegin must not be after rangeEnd",
		},
		{
			Scenario: "extra ranges: /0 networkCIDR is rejected",
			Ironic: metal3api.IronicSpec{
				Networking: metal3api.Networking{
					IPAddress: "10.0.0.1",
					Interface: "eth0",
					DHCP: &metal3api.DHCP{
						NetworkCIDR: "10.0.0.0/24",
						RangeBegin:  "10.0.0.10",
						RangeEnd:    "10.0.0.100",
						ExtraRanges: []metal3api.DHCPRange{
							{NetworkCIDR: "0.0.0.0/0", RangeBegin: "192.168.1.10", RangeEnd: "192.168.1.200"},
						},
					},
				},
			},
			ExpectedError: "non-zero prefix length",
		},
		{
			Scenario: "extra ranges: pool overlapping the main range is rejected",
			Ironic: metal3api.IronicSpec{
				Networking: metal3api.Networking{
					IPAddress: "10.0.0.1",
					Interface: "eth0",
					DHCP: &metal3api.DHCP{
						NetworkCIDR: "10.0.0.0/16",
						RangeBegin:  "10.0.1.10",
						RangeEnd:    "10.0.1.100",
						ExtraRanges: []metal3api.DHCPRange{
							{NetworkCIDR: "10.0.0.0/16", RangeBegin: "10.0.1.50", RangeEnd: "10.0.1.200"},
						},
					},
				},
			},
			ExpectedError: "overlap",
		},
		{
			Scenario: "extra ranges: duplicate pools are rejected",
			Ironic: metal3api.IronicSpec{
				Networking: metal3api.Networking{
					IPAddress: "10.0.0.1",
					Interface: "eth0",
					DHCP: &metal3api.DHCP{
						NetworkCIDR: "10.0.0.0/24",
						RangeBegin:  "10.0.0.10",
						RangeEnd:    "10.0.0.100",
						ExtraRanges: []metal3api.DHCPRange{
							{NetworkCIDR: "192.168.1.0/24", RangeBegin: "192.168.1.10", RangeEnd: "192.168.1.200"},
							{NetworkCIDR: "192.168.1.0/24", RangeBegin: "192.168.1.10", RangeEnd: "192.168.1.200"},
						},
					},
				},
			},
			ExpectedError: "overlap",
		},
		{
			Scenario: "extra ranges: adjacent pools in one subnet are valid",
			Ironic: metal3api.IronicSpec{
				Networking: metal3api.Networking{
					IPAddress: "10.0.0.1",
					Interface: "eth0",
					DHCP: &metal3api.DHCP{
						NetworkCIDR: "10.0.0.0/24",
						RangeBegin:  "10.0.0.10",
						RangeEnd:    "10.0.0.100",
						ExtraRanges: []metal3api.DHCPRange{
							{NetworkCIDR: "10.0.0.0/24", RangeBegin: "10.0.0.101", RangeEnd: "10.0.0.200"},
						},
					},
				},
			},
		},
		{
			Scenario: "extra ranges: IPv6 per-range gateway is rejected",
			Ironic: metal3api.IronicSpec{
				Networking: metal3api.Networking{
					IPAddress: "fd69:158d:692a::1",
					Interface: "eth0",
					DHCP: &metal3api.DHCP{
						NetworkCIDR: "fd69:158d:692a::/64",
						RangeBegin:  "fd69:158d:692a::3000",
						RangeEnd:    "fd69:158d:692a::3fff",
						ExtraRanges: []metal3api.DHCPRange{
							{
								NetworkCIDR:    "fd69:158d:692a:1::/64",
								RangeBegin:     "fd69:158d:692a:1::3000",
								RangeEnd:       "fd69:158d:692a:1::3fff",
								GatewayAddress: "fd69:158d:692a:1::1",
							},
						},
					},
				},
			},
			ExpectedError: "IPv6 per-range gateway is not supported",
		},
		{
			Scenario: "HA incompatible with ServiceMonitor",
			Ironic: metal3api.IronicSpec{
				Database: &metal3api.Database{
					CredentialsName: "test",
					Host:            "example.com",
					Name:            "ironic",
				},
				HighAvailability: true,
				PrometheusExporter: &metal3api.PrometheusExporter{
					Enabled:     true,
					BindAddress: "0.0.0.0",
				},
			},
			ExpectedError: "ServiceMonitor support is currently incompatible with the highly available architecture",
		},
		{
			// With the default bindAddress of "0.0.0.0", ServiceMonitor must be valid.
			Scenario: "ServiceMonitor with default bindAddress is valid",
			Ironic: metal3api.IronicSpec{
				PrometheusExporter: &metal3api.PrometheusExporter{
					Enabled: true,
				},
			},
		},
		{
			Scenario: "ServiceMonitor incompatible with explicit loopback bindAddress",
			Ironic: metal3api.IronicSpec{
				PrometheusExporter: &metal3api.PrometheusExporter{
					Enabled:     true,
					BindAddress: "127.0.0.1",
				},
			},
			ExpectedError: "ServiceMonitor is not compatible with a loopback bindAddress",
		},
		{
			Scenario: "ServiceMonitor incompatible with IPv6 loopback bindAddress",
			Ironic: metal3api.IronicSpec{
				PrometheusExporter: &metal3api.PrometheusExporter{
					Enabled:     true,
					BindAddress: "::1",
				},
			},
			ExpectedError: "ServiceMonitor is not compatible with a loopback bindAddress",
		},
		{
			Scenario: "ServiceMonitor with bindAddress 0.0.0.0 is valid",
			Ironic: metal3api.IronicSpec{
				PrometheusExporter: &metal3api.PrometheusExporter{
					Enabled:     true,
					BindAddress: "0.0.0.0",
				},
			},
		},
		{
			Scenario: "ServiceMonitor with specific IP bindAddress is valid",
			Ironic: metal3api.IronicSpec{
				PrometheusExporter: &metal3api.PrometheusExporter{
					Enabled:     true,
					BindAddress: "192.168.1.10",
				},
			},
		},
		{
			// disableServiceMonitor must allow a loopback bindAddress that would otherwise
			// be rejected when ServiceMonitor creation is enabled.
			Scenario: "disableServiceMonitor bypasses loopback bindAddress requirement",
			Ironic: metal3api.IronicSpec{
				PrometheusExporter: &metal3api.PrometheusExporter{
					Enabled:               true,
					DisableServiceMonitor: true,
					BindAddress:           "127.0.0.1",
				},
			},
		},
		{
			// Disabled exporter with default (loopback) bindAddress must pass validation
			// even though DisableServiceMonitor defaults to false. The loopback restriction
			// only applies when the exporter is actually enabled.
			Scenario: "disabled exporter with default bindAddress passes validation",
			Ironic: metal3api.IronicSpec{
				PrometheusExporter: &metal3api.PrometheusExporter{
					Enabled: false,
				},
			},
		},
		{
			// Disabled exporter with explicit loopback bindAddress must also pass.
			Scenario: "disabled exporter with loopback bindAddress passes validation",
			Ironic: metal3api.IronicSpec{
				PrometheusExporter: &metal3api.PrometheusExporter{
					Enabled:     false,
					BindAddress: "127.0.0.1",
				},
			},
		},
		{
			// Disabled exporter with ServiceMonitor still enabled (disableServiceMonitor: false)
			// and a loopback address must not be rejected – the combination is only invalid
			// when the exporter is running and would actually be scraped.
			Scenario: "disabled exporter with ServiceMonitor enabled and loopback bindAddress passes validation",
			Ironic: metal3api.IronicSpec{
				PrometheusExporter: &metal3api.PrometheusExporter{
					Enabled:               false,
					DisableServiceMonitor: false,
					BindAddress:           "127.0.0.1",
				},
			},
		},
		{
			Scenario: "invalid bindAddress",
			Ironic: metal3api.IronicSpec{
				PrometheusExporter: &metal3api.PrometheusExporter{
					Enabled:     true,
					BindAddress: "not-an-ip",
				},
			},
			ExpectedError: "bindAddress \"not-an-ip\" is not a valid IP address",
		},
		{
			Scenario: "valid agent images single architecture x86_64",
			Ironic: metal3api.IronicSpec{
				Overrides: &metal3api.Overrides{
					AgentImages: []metal3api.AgentImages{
						{
							Architecture: metal3api.ArchX86_64,
							Kernel:       "file:///shared/html/images/ipa.x86_64.kernel",
							Initramfs:    "file:///shared/html/images/ipa.x86_64.initramfs",
						},
					},
				},
			},
		},
		{
			Scenario: "valid agent images single architecture aarch64",
			Ironic: metal3api.IronicSpec{
				Overrides: &metal3api.Overrides{
					AgentImages: []metal3api.AgentImages{
						{
							Architecture: metal3api.ArchAarch64,
							Kernel:       "file:///shared/html/images/ipa.aarch64.kernel",
							Initramfs:    "file:///shared/html/images/ipa.aarch64.initramfs",
						},
					},
				},
			},
		},
		{
			Scenario: "valid agent images multiple architectures",
			Ironic: metal3api.IronicSpec{
				Overrides: &metal3api.Overrides{
					AgentImages: []metal3api.AgentImages{
						{
							Architecture: metal3api.ArchX86_64,
							Kernel:       "file:///shared/html/images/ipa.x86_64.kernel",
							Initramfs:    "file:///shared/html/images/ipa.x86_64.initramfs",
						},
						{
							Architecture: metal3api.ArchAarch64,
							Kernel:       "file:///shared/html/images/ipa.aarch64.kernel",
							Initramfs:    "file:///shared/html/images/ipa.aarch64.initramfs",
						},
					},
				},
			},
		},
		{
			Scenario: "valid agent images default (empty architecture)",
			Ironic: metal3api.IronicSpec{
				Overrides: &metal3api.Overrides{
					AgentImages: []metal3api.AgentImages{
						{
							Kernel:    "file:///shared/html/images/ipa.kernel",
							Initramfs: "file:///shared/html/images/ipa.initramfs",
						},
					},
				},
			},
		},
		{
			Scenario: "valid agent images default with architecture-specific",
			Ironic: metal3api.IronicSpec{
				Overrides: &metal3api.Overrides{
					AgentImages: []metal3api.AgentImages{
						{
							Kernel:    "file:///shared/html/images/ipa.kernel",
							Initramfs: "file:///shared/html/images/ipa.initramfs",
						},
						{
							Architecture: metal3api.ArchX86_64,
							Kernel:       "file:///shared/html/images/ipa.x86_64.kernel",
							Initramfs:    "file:///shared/html/images/ipa.x86_64.initramfs",
						},
					},
				},
			},
		},
		{
			Scenario: "agent images duplicate default (empty architecture)",
			Ironic: metal3api.IronicSpec{
				Overrides: &metal3api.Overrides{
					AgentImages: []metal3api.AgentImages{
						{
							Kernel:    "file:///shared/html/images/ipa.kernel",
							Initramfs: "file:///shared/html/images/ipa.initramfs",
						},
						{
							Kernel:    "file:///shared/html/images/ipa.v2.kernel",
							Initramfs: "file:///shared/html/images/ipa.v2.initramfs",
						},
					},
				},
			},
			ExpectedError: "overrides.agentImages: duplicate default (empty architecture) entry",
		},
		{
			Scenario: "agent images empty kernel",
			Ironic: metal3api.IronicSpec{
				Overrides: &metal3api.Overrides{
					AgentImages: []metal3api.AgentImages{
						{
							Architecture: metal3api.ArchX86_64,
							Initramfs:    "file:///shared/html/images/ipa.initramfs",
						},
					},
				},
			},
			ExpectedError: "overrides.agentImages[0]: kernel is required",
		},
		{
			Scenario: "agent images empty initramfs",
			Ironic: metal3api.IronicSpec{
				Overrides: &metal3api.Overrides{
					AgentImages: []metal3api.AgentImages{
						{
							Architecture: metal3api.ArchX86_64,
							Kernel:       "file:///shared/html/images/ipa.kernel",
						},
					},
				},
			},
			ExpectedError: "overrides.agentImages[0]: initramfs is required",
		},
		{
			Scenario: "agent images duplicate architecture",
			Ironic: metal3api.IronicSpec{
				Overrides: &metal3api.Overrides{
					AgentImages: []metal3api.AgentImages{
						{
							Architecture: metal3api.ArchX86_64,
							Kernel:       "file:///shared/html/images/ipa.x86_64.kernel",
							Initramfs:    "file:///shared/html/images/ipa.x86_64.initramfs",
						},
						{
							Architecture: metal3api.ArchX86_64,
							Kernel:       "file:///shared/html/images/ipa.x86_64.v2.kernel",
							Initramfs:    "file:///shared/html/images/ipa.x86_64.v2.initramfs",
						},
					},
				},
			},
			ExpectedError: "overrides.agentImages: duplicate architecture \"x86_64\"",
		},
		{
			Scenario: "agent images with http URL",
			Ironic: metal3api.IronicSpec{
				Overrides: &metal3api.Overrides{
					AgentImages: []metal3api.AgentImages{
						{
							Architecture: metal3api.ArchX86_64,
							Kernel:       "http://example.com/ipa.kernel",
							Initramfs:    "http://example.com/ipa.initramfs",
						},
					},
				},
			},
		},
		{
			Scenario: "agent images with https URL",
			Ironic: metal3api.IronicSpec{
				Overrides: &metal3api.Overrides{
					AgentImages: []metal3api.AgentImages{
						{
							Architecture: metal3api.ArchX86_64,
							Kernel:       "https://example.com/ipa.kernel",
							Initramfs:    "https://example.com/ipa.initramfs",
						},
					},
				},
			},
		},
		{
			Scenario: "agent images with oci URL",
			Ironic: metal3api.IronicSpec{
				Overrides: &metal3api.Overrides{
					AgentImages: []metal3api.AgentImages{
						{
							Architecture: metal3api.ArchX86_64,
							Kernel:       "oci://registry.example.com/ipa-kernel:latest",
							Initramfs:    "oci://registry.example.com/ipa-initramfs:latest",
						},
					},
				},
			},
		},
		{
			Scenario: "agent images with whitespace-only kernel",
			Ironic: metal3api.IronicSpec{
				Overrides: &metal3api.Overrides{
					AgentImages: []metal3api.AgentImages{
						{
							Architecture: metal3api.ArchX86_64,
							Kernel:       "   ",
							Initramfs:    "file:///shared/html/images/ipa.initramfs",
						},
					},
				},
			},
			ExpectedError: "overrides.agentImages[0]: kernel is required",
		},
		{
			Scenario: "agent images with whitespace-only initramfs",
			Ironic: metal3api.IronicSpec{
				Overrides: &metal3api.Overrides{
					AgentImages: []metal3api.AgentImages{
						{
							Architecture: metal3api.ArchX86_64,
							Kernel:       "file:///shared/html/images/ipa.kernel",
							Initramfs:    "  \t ",
						},
					},
				},
			},
			ExpectedError: "overrides.agentImages[0]: initramfs is required",
		},
		{
			Scenario: "agent images with whitespace-padded URL",
			Ironic: metal3api.IronicSpec{
				Overrides: &metal3api.Overrides{
					AgentImages: []metal3api.AgentImages{
						{
							Architecture: metal3api.ArchX86_64,
							Kernel:       "  file:///shared/html/images/ipa.kernel  ",
							Initramfs:    "  file:///shared/html/images/ipa.initramfs  ",
						},
					},
				},
			},
		},
		{
			Scenario: "agent images with invalid kernel URL",
			Ironic: metal3api.IronicSpec{
				Overrides: &metal3api.Overrides{
					AgentImages: []metal3api.AgentImages{
						{
							Architecture: metal3api.ArchX86_64,
							Kernel:       "://invalid-url",
							Initramfs:    "file:///shared/html/images/ipa.initramfs",
						},
					},
				},
			},
			ExpectedError: "overrides.agentImages[0].kernel: invalid URL format",
		},
		{
			Scenario: "agent images with invalid initramfs URL",
			Ironic: metal3api.IronicSpec{
				Overrides: &metal3api.Overrides{
					AgentImages: []metal3api.AgentImages{
						{
							Architecture: metal3api.ArchX86_64,
							Kernel:       "file:///shared/html/images/ipa.kernel",
							Initramfs:    "not a url",
						},
					},
				},
			},
			ExpectedError: "overrides.agentImages[0].initramfs: unsupported protocol",
		},
		{
			Scenario: "agent images with unsupported kernel protocol",
			Ironic: metal3api.IronicSpec{
				Overrides: &metal3api.Overrides{
					AgentImages: []metal3api.AgentImages{
						{
							Architecture: metal3api.ArchX86_64,
							Kernel:       "ftp://example.com/ipa.kernel",
							Initramfs:    "file:///shared/html/images/ipa.initramfs",
						},
					},
				},
			},
			ExpectedError: "overrides.agentImages[0].kernel: unsupported protocol \"ftp\"",
		},
		{
			Scenario: "agent images with non-absolute file URL kernel",
			Ironic: metal3api.IronicSpec{
				Overrides: &metal3api.Overrides{
					AgentImages: []metal3api.AgentImages{
						{
							Architecture: metal3api.ArchX86_64,
							Kernel:       "file://relative/path",
							Initramfs:    "file:///shared/html/images/ipa.initramfs",
						},
					},
				},
			},
			ExpectedError: "overrides.agentImages[0].kernel: file URL must use an absolute path",
		},
		{
			Scenario: "agent images with http URL missing host",
			Ironic: metal3api.IronicSpec{
				Overrides: &metal3api.Overrides{
					AgentImages: []metal3api.AgentImages{
						{
							Architecture: metal3api.ArchX86_64,
							Kernel:       "http:///path/only",
							Initramfs:    "file:///shared/html/images/ipa.initramfs",
						},
					},
				},
			},
			ExpectedError: "overrides.agentImages[0].kernel: http URL must include a host",
		},
		{
			Scenario: "agent images with oci URL missing host",
			Ironic: metal3api.IronicSpec{
				Overrides: &metal3api.Overrides{
					AgentImages: []metal3api.AgentImages{
						{
							Architecture: metal3api.ArchX86_64,
							Kernel:       "oci:///path/only",
							Initramfs:    "file:///shared/html/images/ipa.initramfs",
						},
					},
				},
			},
			ExpectedError: "overrides.agentImages[0].kernel: oci URL must include a registry host",
		},
		{
			Scenario: "agent images with unsupported initramfs protocol",
			Ironic: metal3api.IronicSpec{
				Overrides: &metal3api.Overrides{
					AgentImages: []metal3api.AgentImages{
						{
							Architecture: metal3api.ArchX86_64,
							Kernel:       "file:///shared/html/images/ipa.kernel",
							Initramfs:    "ssh://example.com/ipa.initramfs",
						},
					},
				},
			},
			ExpectedError: "overrides.agentImages[0].initramfs: unsupported protocol \"ssh\"",
		},
		{
			Scenario: "networking service with access mode provider network",
			Ironic: metal3api.IronicSpec{
				NetworkingService: &metal3api.NetworkingService{
					Enabled: true,
					ProviderNetworks: []metal3api.ProviderNetworkConfig{
						{Type: "idle", Mode: metal3api.SwitchportModeAccess, NativeVLAN: 100},
					},
				},
			},
		},
		{
			Scenario: "networking service with trunk mode provider network",
			Ironic: metal3api.IronicSpec{
				NetworkingService: &metal3api.NetworkingService{
					Enabled: true,
					ProviderNetworks: []metal3api.ProviderNetworkConfig{
						{Type: "inspection", Mode: metal3api.SwitchportModeTrunk, NativeVLAN: 100, AllowedVLANs: []string{"100", "200", "300"}},
					},
				},
			},
		},
		{
			Scenario: "networking service with trunk mode and VLAN ranges",
			Ironic: metal3api.IronicSpec{
				NetworkingService: &metal3api.NetworkingService{
					Enabled: true,
					ProviderNetworks: []metal3api.ProviderNetworkConfig{
						{Type: "inspection", Mode: metal3api.SwitchportModeTrunk, NativeVLAN: 100, AllowedVLANs: []string{"200-210", "300", "400-500"}},
					},
				},
			},
		},
		{
			Scenario: "networking service with hybrid mode provider network",
			Ironic: metal3api.IronicSpec{
				NetworkingService: &metal3api.NetworkingService{
					Enabled: true,
					ProviderNetworks: []metal3api.ProviderNetworkConfig{
						{Type: "cleaning", Mode: metal3api.SwitchportModeHybrid, NativeVLAN: 100, AllowedVLANs: []string{"100", "200"}},
					},
				},
			},
		},
		{
			Scenario: "networking service access mode with allowedVLANs",
			Ironic: metal3api.IronicSpec{
				NetworkingService: &metal3api.NetworkingService{
					Enabled: true,
					ProviderNetworks: []metal3api.ProviderNetworkConfig{
						{Type: "idle", Mode: metal3api.SwitchportModeAccess, NativeVLAN: 100, AllowedVLANs: []string{"100"}},
					},
				},
			},
			ExpectedError: "allowedVLANs cannot be set in access mode",
		},
		{
			Scenario: "networking service with invalid VLAN range",
			Ironic: metal3api.IronicSpec{
				NetworkingService: &metal3api.NetworkingService{
					Enabled: true,
					ProviderNetworks: []metal3api.ProviderNetworkConfig{
						{Type: "inspection", Mode: metal3api.SwitchportModeTrunk, NativeVLAN: 100, AllowedVLANs: []string{"500-200"}},
					},
				},
			},
			ExpectedError: "start (500) must be less than end (200)",
		},
		{
			Scenario: "networking service with out of range VLAN",
			Ironic: metal3api.IronicSpec{
				NetworkingService: &metal3api.NetworkingService{
					Enabled: true,
					ProviderNetworks: []metal3api.ProviderNetworkConfig{
						{Type: "inspection", Mode: metal3api.SwitchportModeTrunk, NativeVLAN: 100, AllowedVLANs: []string{"5000"}},
					},
				},
			},
			ExpectedError: "VLAN ID 5000 is out of range",
		},
		{
			Scenario: "networking service trunk mode without allowedVLANs",
			Ironic: metal3api.IronicSpec{
				NetworkingService: &metal3api.NetworkingService{
					Enabled: true,
					ProviderNetworks: []metal3api.ProviderNetworkConfig{
						{Type: "inspection", Mode: metal3api.SwitchportModeTrunk, NativeVLAN: 100},
					},
				},
			},
			ExpectedError: "allowedVLANs required for trunk mode",
		},
		{
			Scenario: "networking service hybrid mode without allowedVLANs",
			Ironic: metal3api.IronicSpec{
				NetworkingService: &metal3api.NetworkingService{
					Enabled: true,
					ProviderNetworks: []metal3api.ProviderNetworkConfig{
						{Type: "cleaning", Mode: metal3api.SwitchportModeHybrid, NativeVLAN: 100},
					},
				},
			},
			ExpectedError: "allowedVLANs required for hybrid mode",
		},
		{
			Scenario: "networking service with duplicate provider network types",
			Ironic: metal3api.IronicSpec{
				NetworkingService: &metal3api.NetworkingService{
					Enabled: true,
					ProviderNetworks: []metal3api.ProviderNetworkConfig{
						{Type: "idle", Mode: metal3api.SwitchportModeAccess, NativeVLAN: 100},
						{Type: "idle", Mode: metal3api.SwitchportModeAccess, NativeVLAN: 200},
					},
				},
			},
			ExpectedError: "duplicate provider network type",
		},
		{
			Scenario: "valid toleration with Exists operator and no key",
			Ironic: metal3api.IronicSpec{
				Overrides: &metal3api.Overrides{
					Tolerations: []corev1.Toleration{
						{Operator: corev1.TolerationOpExists, Effect: corev1.TaintEffectNoSchedule},
					},
				},
			},
		},
		{
			Scenario: "valid toleration with key and Equal operator",
			Ironic: metal3api.IronicSpec{
				Overrides: &metal3api.Overrides{
					Tolerations: []corev1.Toleration{
						{
							Key:      "node-role.kubernetes.io/control-plane",
							Operator: corev1.TolerationOpEqual,
							Value:    "true",
							Effect:   corev1.TaintEffectNoSchedule,
						},
					},
				},
			},
		},
		{
			Scenario: "valid toleration with tolerationSeconds and NoExecute",
			Ironic: metal3api.IronicSpec{
				Overrides: &metal3api.Overrides{
					Tolerations: []corev1.Toleration{
						{
							Key:               "example.com/taint",
							Operator:          corev1.TolerationOpExists,
							Effect:            corev1.TaintEffectNoExecute,
							TolerationSeconds: ptr.To(int64(30)),
						},
					},
				},
			},
		},
		{
			Scenario: "toleration with invalid operator",
			Ironic: metal3api.IronicSpec{
				Overrides: &metal3api.Overrides{
					Tolerations: []corev1.Toleration{
						{Key: "example.com/taint", Operator: "Invalid"},
					},
				},
			},
			ExpectedError: `overrides.tolerations[0]: invalid operator "Invalid"`,
		},
		{
			Scenario: "toleration with empty key and non-Exists operator",
			Ironic: metal3api.IronicSpec{
				Overrides: &metal3api.Overrides{
					Tolerations: []corev1.Toleration{
						{Operator: corev1.TolerationOpEqual, Value: "true"},
					},
				},
			},
			ExpectedError: `overrides.tolerations[0]: operator must be "Exists" when key is empty`,
		},
		{
			Scenario: "toleration with invalid key",
			Ironic: metal3api.IronicSpec{
				Overrides: &metal3api.Overrides{
					Tolerations: []corev1.Toleration{
						{Key: "not a valid key!", Operator: corev1.TolerationOpExists},
					},
				},
			},
			ExpectedError: `overrides.tolerations[0]: invalid key "not a valid key!"`,
		},
		{
			Scenario: "toleration with value set on Exists operator",
			Ironic: metal3api.IronicSpec{
				Overrides: &metal3api.Overrides{
					Tolerations: []corev1.Toleration{
						{Key: "example.com/taint", Operator: corev1.TolerationOpExists, Value: "true"},
					},
				},
			},
			ExpectedError: `overrides.tolerations[0]: value must be empty when operator is "Exists"`,
		},
		{
			Scenario: "toleration with invalid value",
			Ironic: metal3api.IronicSpec{
				Overrides: &metal3api.Overrides{
					Tolerations: []corev1.Toleration{
						{Key: "example.com/taint", Operator: corev1.TolerationOpEqual, Value: "not valid!"},
					},
				},
			},
			ExpectedError: `overrides.tolerations[0]: invalid value "not valid!"`,
		},
		{
			Scenario: "toleration with invalid effect",
			Ironic: metal3api.IronicSpec{
				Overrides: &metal3api.Overrides{
					Tolerations: []corev1.Toleration{
						{Key: "example.com/taint", Operator: corev1.TolerationOpExists, Effect: "Invalid"},
					},
				},
			},
			ExpectedError: `overrides.tolerations[0]: invalid effect "Invalid"`,
		},
		{
			Scenario: "toleration with tolerationSeconds on non-NoExecute effect",
			Ironic: metal3api.IronicSpec{
				Overrides: &metal3api.Overrides{
					Tolerations: []corev1.Toleration{
						{
							Key:               "example.com/taint",
							Operator:          corev1.TolerationOpExists,
							Effect:            corev1.TaintEffectNoSchedule,
							TolerationSeconds: ptr.To(int64(30)),
						},
					},
				},
			},
			ExpectedError: `overrides.tolerations[0]: tolerationSeconds is only valid with effect "NoExecute"`,
		},
		{
			Scenario: "valid interface name",
			Ironic: metal3api.IronicSpec{
				Networking: metal3api.Networking{Interface: "eno1.100"},
			},
		},
		{
			Scenario: "interface name with a leading underscore",
			Ironic: metal3api.IronicSpec{
				Networking: metal3api.Networking{Interface: "_provision"},
			},
		},
		{
			Scenario: "interface name is a single dot",
			Ironic: metal3api.IronicSpec{
				Networking: metal3api.Networking{Interface: "."},
			},
			ExpectedError: "not a valid interface name",
		},
		{
			Scenario: "interface name is dotdot",
			Ironic: metal3api.IronicSpec{
				Networking: metal3api.Networking{Interface: ".."},
			},
			ExpectedError: "not a valid interface name",
		},
		{
			Scenario: "interface name with space",
			Ironic: metal3api.IronicSpec{
				Networking: metal3api.Networking{Interface: "eth 0"},
			},
			ExpectedError: "networking.interface",
		},
		{
			Scenario: "interface name with shell metacharacters",
			Ironic: metal3api.IronicSpec{
				Networking: metal3api.Networking{Interface: "eth0;id"},
			},
			ExpectedError: "not a valid interface name",
		},
		{
			Scenario: "interface name longer than 15 characters",
			Ironic: metal3api.IronicSpec{
				Networking: metal3api.Networking{Interface: "enx0011223344556"},
			},
			ExpectedError: "not a valid interface name",
		},
		{
			Scenario: "valid MAC addresses",
			Ironic: metal3api.IronicSpec{
				Networking: metal3api.Networking{
					MACAddresses: []string{"00:11:22:33:44:55", "AA:BB:CC:DD:EE:FF"},
				},
			},
		},
		{
			Scenario: "MAC address with hyphens",
			Ironic: metal3api.IronicSpec{
				Networking: metal3api.Networking{
					MACAddresses: []string{"aa-bb-cc-dd-ee-ff"},
				},
			},
			ExpectedError: "colon-separated MAC address",
		},
		{
			Scenario: "MAC address with dots",
			Ironic: metal3api.IronicSpec{
				Networking: metal3api.Networking{
					MACAddresses: []string{"aabb.ccdd.eeff"},
				},
			},
			ExpectedError: "colon-separated MAC address",
		},
		{
			Scenario: "invalid MAC address",
			Ironic: metal3api.IronicSpec{
				Networking: metal3api.Networking{
					MACAddresses: []string{"not-a-mac"},
				},
			},
			ExpectedError: "colon-separated MAC address",
		},
		{
			Scenario: "empty MAC address",
			Ironic: metal3api.IronicSpec{
				Networking: metal3api.Networking{
					MACAddresses: []string{""},
				},
			},
			ExpectedError: "networking.macAddresses[0] must not be empty",
		},
		{
			Scenario: "database host with a trailing DNS root dot",
			Ironic: metal3api.IronicSpec{
				Database: &metal3api.Database{
					CredentialsName: "test",
					Host:            "mariadb.database.svc.cluster.local.",
					Name:            "ironic",
				},
			},
		},
		{
			Scenario: "database host with a non-default port",
			Ironic: metal3api.IronicSpec{
				Database: &metal3api.Database{
					CredentialsName: "test",
					Host:            "db.example.com:3307",
					Name:            "ironic",
				},
			},
		},
		{
			Scenario: "database host with a trailing DNS root dot and port",
			Ironic: metal3api.IronicSpec{
				Database: &metal3api.Database{
					CredentialsName: "test",
					Host:            "db.example.com.:3307",
					Name:            "ironic",
				},
			},
		},
		{
			Scenario: "valid database host IPv4 with port",
			Ironic: metal3api.IronicSpec{
				Database: &metal3api.Database{
					CredentialsName: "test",
					Host:            "192.0.2.1:3306",
					Name:            "ironic",
				},
			},
		},
		{
			Scenario: "valid bracketed database host IPv6",
			Ironic: metal3api.IronicSpec{
				Database: &metal3api.Database{
					CredentialsName: "test",
					Host:            "[2001:db8::1]",
					Name:            "ironic",
				},
			},
		},
		{
			Scenario: "valid bracketed database host IPv6 with port",
			Ironic: metal3api.IronicSpec{
				Database: &metal3api.Database{
					CredentialsName: "test",
					Host:            "[2001:db8::1]:3307",
					Name:            "ironic",
				},
			},
		},
		{
			Scenario: "bare database host IPv6",
			Ironic: metal3api.IronicSpec{
				Database: &metal3api.Database{
					CredentialsName: "test",
					Host:            "2001:db8::1",
					Name:            "ironic",
				},
			},
			ExpectedError: "must use brackets",
		},
		{
			Scenario: "database host with an invalid port",
			Ironic: metal3api.IronicSpec{
				Database: &metal3api.Database{
					CredentialsName: "test",
					Host:            "db.example.com:99999",
					Name:            "ironic",
				},
			},
			ExpectedError: "invalid port",
		},
		{
			Scenario: "database host is not a hostname or IP",
			Ironic: metal3api.IronicSpec{
				Database: &metal3api.Database{
					CredentialsName: "test",
					Host:            "not_a_host",
					Name:            "ironic",
				},
			},
			ExpectedError: "database.host",
		},
		{
			Scenario: "database name with whitespace",
			Ironic: metal3api.IronicSpec{
				Database: &metal3api.Database{
					CredentialsName: "test",
					Host:            "example.com",
					Name:            "ironic db",
				},
			},
			ExpectedError: "database.name",
		},
		{
			Scenario: "valid image references and ramdisk branch",
			Ironic: metal3api.IronicSpec{
				Images: metal3api.Images{
					Ironic:                  "quay.io/example/ironic:latest",
					Keepalived:              "quay.io/example/keepalived:1.2.3",
					DeployRamdiskDownloader: "quay.io/example/downloader:latest",
					DeployRamdiskBranch:     "stable/x.y",
				},
			},
		},
		{
			Scenario: "image reference with newline",
			Ironic: metal3api.IronicSpec{
				Images: metal3api.Images{
					Ironic: "quay.io/example/ironic:latest\nmalicious",
				},
			},
			ExpectedError: "images.ironic",
		},
		{
			Scenario: "ramdisk branch with space",
			Ironic: metal3api.IronicSpec{
				Images: metal3api.Images{DeployRamdiskBranch: "stable branch"},
			},
			ExpectedError: "images.deployRamdiskBranch",
		},
		{
			Scenario: "valid inspection collectors and VLAN interfaces",
			Ironic: metal3api.IronicSpec{
				Inspection: metal3api.Inspection{
					Collectors:     []string{"default", "pci-devices"},
					VLANInterfaces: []string{"eth0", "enp94s0f0np0.100", "_provision.100"},
				},
			},
		},
		{
			Scenario: "collector containing the list separator",
			Ironic: metal3api.IronicSpec{
				Inspection: metal3api.Inspection{
					Collectors: []string{"default,logs"},
				},
			},
			ExpectedError: `inspection.collectors[0] "default,logs" must not contain ","`,
		},
		{
			Scenario: "VLAN interface with whitespace",
			Ironic: metal3api.IronicSpec{
				Inspection: metal3api.Inspection{
					VLANInterfaces: []string{"eth 0"},
				},
			},
			ExpectedError: "inspection.vlanInterfaces[0]",
		},
		{
			Scenario: "valid extraConfig and kernel parameters",
			Ironic: metal3api.IronicSpec{
				ExtraConfig: []metal3api.ExtraConfig{
					{Group: "pxe", Name: "boot_retry_timeout", Value: "1200"},
					{Group: "agent", Name: "deploy_logs_collect", Value: "always on"},
				},
				DeployRamdisk: metal3api.DeployRamdisk{
					ExtraKernelParams: "console=ttyS0,115200 quiet",
					SSHKey:            "ssh-rsa AAAA user@host\n",
				},
			},
		},
		{
			Scenario: "extraConfig group is not an environment name component",
			Ironic: metal3api.IronicSpec{
				ExtraConfig: []metal3api.ExtraConfig{
					{Group: "pxe group", Name: "timeout", Value: "10"},
				},
			},
			ExpectedError: "extraConfig[0].group",
		},
		{
			Scenario: "extraConfig value with newline",
			Ironic: metal3api.IronicSpec{
				ExtraConfig: []metal3api.ExtraConfig{
					{Group: "pxe", Name: "timeout", Value: "10\nmalicious"},
				},
			},
			ExpectedError: "extraConfig[0].value",
		},
		{
			Scenario: "renaming extraConfig leaves a stored value unchanged",
			Ironic: metal3api.IronicSpec{
				ExtraConfig: []metal3api.ExtraConfig{
					{Group: "pxe group", Name: "retry_timeout", Value: "10\nstored"},
				},
			},
			OldIronic: &metal3api.IronicSpec{
				ExtraConfig: []metal3api.ExtraConfig{
					{Group: "pxe group", Name: "timeout", Value: "10\nstored"},
				},
			},
		},
		{
			Scenario: "changing extraConfig value introduces a newline",
			Ironic: metal3api.IronicSpec{
				ExtraConfig: []metal3api.ExtraConfig{
					{Group: "pxe", Name: "timeout", Value: "10\nmalicious"},
				},
			},
			OldIronic: &metal3api.IronicSpec{
				ExtraConfig: []metal3api.ExtraConfig{
					{Group: "pxe", Name: "timeout", Value: "10"},
				},
			},
			ExpectedError: "extraConfig[0].value",
		},
		{
			Scenario: "kernel parameters with embedded newline",
			Ironic: metal3api.IronicSpec{
				DeployRamdisk: metal3api.DeployRamdisk{
					ExtraKernelParams: "console=ttyS0\nquiet",
				},
			},
			ExpectedError: "deployRamdisk.extraKernelParams",
		},
		{
			Scenario: "SSH key with embedded newline",
			Ironic: metal3api.IronicSpec{
				DeployRamdisk: metal3api.DeployRamdisk{
					SSHKey: "ssh-rsa\nAAAA",
				},
			},
			ExpectedError: "deployRamdisk.sshKey",
		},
		{
			Scenario: "valid DHCP host and ignore entries",
			Ironic: metal3api.IronicSpec{
				Networking: metal3api.Networking{
					Interface: "eth0",
					DHCP: &metal3api.DHCP{
						NetworkCIDR: "192.168.1.0/24",
						RangeBegin:  "192.168.1.10",
						RangeEnd:    "192.168.1.100",
						Hosts:       []string{"00:11:22:33:44:55,192.168.1.20,host1"},
						Ignore:      []string{"known"},
					},
				},
			},
		},
		{
			Scenario: "DHCP host containing the list separator",
			Ironic: metal3api.IronicSpec{
				Networking: metal3api.Networking{
					Interface: "eth0",
					DHCP: &metal3api.DHCP{
						NetworkCIDR: "192.168.1.0/24",
						RangeBegin:  "192.168.1.10",
						RangeEnd:    "192.168.1.100",
						Hosts:       []string{"00:11:22:33:44:55;192.168.1.20"},
					},
				},
			},
			ExpectedError: `networking.dhcp.hosts[0]`,
		},
		{
			Scenario: "DHCP ignore entry containing the list separator",
			Ironic: metal3api.IronicSpec{
				Networking: metal3api.Networking{
					Interface: "eth0",
					DHCP: &metal3api.DHCP{
						NetworkCIDR: "192.168.1.0/24",
						RangeBegin:  "192.168.1.10",
						RangeEnd:    "192.168.1.100",
						Ignore:      []string{"known,tag"},
					},
				},
			},
			ExpectedError: "networking.dhcp.ignore[0]",
		},
		{
			Scenario: "Keepalived additional interface is not a valid name",
			Ironic: metal3api.IronicSpec{
				Networking: metal3api.Networking{
					Interface: "eth0",
					IPAddress: "192.0.2.2",
					Keepalived: &metal3api.KeepalivedConfig{
						Enabled: true,
						AdditionalVIPs: []metal3api.KeepalivedIP{
							{IPAddress: "192.168.1.50", Interface: "eth1;id"},
						},
					},
				},
			},
			ExpectedError: "networking.keepalived.additionalVIPs[0].interface",
		},
		{
			Scenario: "Keepalived additional interface is invalid while keepalived is disabled",
			Ironic: metal3api.IronicSpec{
				Networking: metal3api.Networking{
					Keepalived: &metal3api.KeepalivedConfig{
						AdditionalVIPs: []metal3api.KeepalivedIP{
							{IPAddress: "192.168.1.50", Interface: "eth1 injected"},
						},
					},
				},
			},
			ExpectedError: "networking.keepalived.additionalVIPs[0].interface",
		},
		{
			Scenario: "enabling keepalived with a valid stored additional interface",
			Ironic: metal3api.IronicSpec{
				Networking: metal3api.Networking{
					Interface: "eth0",
					IPAddress: "192.0.2.2",
					Keepalived: &metal3api.KeepalivedConfig{
						Enabled: true,
						AdditionalVIPs: []metal3api.KeepalivedIP{
							{IPAddress: "192.168.1.50", Interface: "eth1"},
						},
					},
				},
			},
			OldIronic: &metal3api.IronicSpec{
				Networking: metal3api.Networking{
					Interface: "eth0",
					IPAddress: "192.0.2.2",
					Keepalived: &metal3api.KeepalivedConfig{
						AdditionalVIPs: []metal3api.KeepalivedIP{
							{IPAddress: "192.168.1.50", Interface: "eth1"},
						},
					},
				},
			},
		},
		{
			Scenario: "enabling keepalived rechecks a stored additional interface",
			Ironic: metal3api.IronicSpec{
				Networking: metal3api.Networking{
					Interface: "eth0",
					IPAddress: "192.0.2.2",
					Keepalived: &metal3api.KeepalivedConfig{
						Enabled: true,
						AdditionalVIPs: []metal3api.KeepalivedIP{
							{IPAddress: "192.168.1.50", Interface: "eth1 injected"},
						},
					},
				},
			},
			OldIronic: &metal3api.IronicSpec{
				Networking: metal3api.Networking{
					Interface: "eth0",
					IPAddress: "192.0.2.2",
					Keepalived: &metal3api.KeepalivedConfig{
						AdditionalVIPs: []metal3api.KeepalivedIP{
							{IPAddress: "192.168.1.50", Interface: "eth1 injected"},
						},
					},
				},
			},
			ExpectedError: "networking.keepalived.additionalVIPs[0].interface",
		},
		{
			Scenario: "agent image URL with a space",
			Ironic: metal3api.IronicSpec{
				Overrides: &metal3api.Overrides{
					AgentImages: []metal3api.AgentImages{
						{
							Kernel:    "http://example.com/ipa kernel",
							Initramfs: "http://example.com/ipa.initramfs",
						},
					},
				},
			},
			ExpectedError: "invalid whitespace",
		},
		{
			Scenario: "generated certificate without address",
			Ironic: metal3api.IronicSpec{
				TLS: metal3api.TLS{GenerateCertificate: ptr.To(true)},
			},
			ExpectedError: "tls.generateCertificate requires networking.ipAddress",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.Scenario, func(t *testing.T) {
			// Runtime checks keep treating a missing old object as an update of
			// the same spec. Container-input checks still see a create unless
			// the case set OldIronic.
			admissionOld := tc.OldIronic
			if tc.OldIronic == nil {
				tc.OldIronic = &tc.Ironic
			}

			err := ValidateIronic(&tc.Ironic, tc.OldIronic)
			if err == nil {
				err = validateContainerInputs(&tc.Ironic, admissionOld)
			}
			if tc.ExpectedError == "" {
				assert.NoError(t, err)
			} else {
				assert.ErrorContains(t, err, tc.ExpectedError)
			}
		})
	}
}

func TestValidateIronicLeavesStoredContainerInputs(t *testing.T) {
	spec := metal3api.IronicSpec{
		Database: &metal3api.Database{
			CredentialsName: "test",
			Host:            "mariadb.database.svc.cluster.local.",
			Name:            "ironic db",
		},
		Networking: metal3api.Networking{
			Interface: "eth 0",
			DHCP: &metal3api.DHCP{
				NetworkCIDR: "192.168.1.0/24",
				RangeBegin:  "192.168.1.10",
				RangeEnd:    "192.168.1.100",
				Hosts:       []string{"00:11:22:33:44:55;192.168.1.20"},
			},
		},
	}

	require.NoError(t, ValidateIronic(&spec, nil))
	require.Error(t, ValidateIronicAdmission(&spec, nil))
	// Finalizer removal is an update that does not change the spec.
	require.NoError(t, ValidateIronicAdmission(&spec, &spec))

	updated := spec
	updated.Version = "38.0"
	require.NoError(t, ValidateIronicAdmission(&updated, &spec))

	changedInterface := spec
	changedInterface.Networking.Interface = "eth0;id"
	require.Error(t, ValidateIronicAdmission(&changedInterface, &spec))
}

func TestValidateIronicAdmissionRetiredVersion(t *testing.T) {
	spec := metal3api.IronicSpec{Version: "37.0"}
	old := spec.DeepCopy()

	require.ErrorContains(t, ValidateIronicAdmission(&spec, nil), "version 37.0 is not supported")
	require.NoError(t, ValidateIronicAdmission(&spec, old))
	// Admission must not make a retired version deployable by reconciliation.
	require.ErrorContains(t, ValidateIronic(&spec, old), "version 37.0 is not supported")

	changed := spec.DeepCopy()
	changed.DeployRamdisk.ExtraKernelParams = "console=ttyS0"
	require.ErrorContains(t, ValidateIronicAdmission(changed, old), "version 37.0 is not supported")

	changed.Version = "40.0"
	require.NoError(t, ValidateIronicAdmission(changed, old))
}

func TestValidateCASettings(t *testing.T) {
	testCases := []struct {
		Scenario      string
		TLS           metal3api.TLS
		ExpectedError string
	}{
		{
			Scenario: "empty TLS",
		},
		{
			Scenario: "bmcCA with name",
			TLS: metal3api.TLS{
				BMCCA: &metal3api.ResourceReference{
					Name: "my-ca",
					Kind: metal3api.ResourceKindSecret,
				},
			},
		},
		{
			Scenario: "bmcCA without name",
			TLS: metal3api.TLS{
				BMCCA: &metal3api.ResourceReference{
					Kind: metal3api.ResourceKindSecret,
				},
			},
			ExpectedError: "tls.bmcCA.name is required",
		},
		{
			Scenario: "bmcCA consistent with bmcCAName",
			TLS: metal3api.TLS{
				BMCCA: &metal3api.ResourceReference{
					Name: "my-ca",
					Kind: metal3api.ResourceKindSecret,
				},
				BMCCAName: "my-ca",
			},
		},
		{
			Scenario: "bmcCA inconsistent kind with bmcCAName",
			TLS: metal3api.TLS{
				BMCCA: &metal3api.ResourceReference{
					Name: "my-ca",
					Kind: metal3api.ResourceKindConfigMap,
				},
				BMCCAName: "my-ca",
			},
			ExpectedError: "tls.bmcCA and tls.bmcCAName are both set but inconsistent",
		},
		{
			Scenario: "bmcCA inconsistent name with bmcCAName",
			TLS: metal3api.TLS{
				BMCCA: &metal3api.ResourceReference{
					Name: "new-ca",
					Kind: metal3api.ResourceKindSecret,
				},
				BMCCAName: "old-ca",
			},
			ExpectedError: "tls.bmcCA and tls.bmcCAName are both set but inconsistent",
		},
		{
			Scenario: "trustedCA with name",
			TLS: metal3api.TLS{
				TrustedCA: &metal3api.ResourceReferenceWithKey{
					ResourceReference: metal3api.ResourceReference{
						Name: "my-ca",
						Kind: metal3api.ResourceKindConfigMap,
					},
				},
			},
		},
		{
			Scenario: "trustedCA without name",
			TLS: metal3api.TLS{
				TrustedCA: &metal3api.ResourceReferenceWithKey{
					ResourceReference: metal3api.ResourceReference{
						Kind: metal3api.ResourceKindConfigMap,
					},
				},
			},
			ExpectedError: "tls.trustedCA.name is required",
		},
		{
			Scenario: "trustedCA consistent with trustedCAName",
			TLS: metal3api.TLS{
				TrustedCA: &metal3api.ResourceReferenceWithKey{
					ResourceReference: metal3api.ResourceReference{
						Name: "my-ca",
						Kind: metal3api.ResourceKindConfigMap,
					},
				},
				TrustedCAName: "my-ca",
			},
		},
		{
			Scenario: "trustedCA inconsistent kind with trustedCAName",
			TLS: metal3api.TLS{
				TrustedCA: &metal3api.ResourceReferenceWithKey{
					ResourceReference: metal3api.ResourceReference{
						Name: "my-ca",
						Kind: metal3api.ResourceKindSecret,
					},
				},
				TrustedCAName: "my-ca",
			},
			ExpectedError: "tls.trustedCA and tls.trustedCAName are both set but inconsistent",
		},
		{
			Scenario: "trustedCA inconsistent name with trustedCAName",
			TLS: metal3api.TLS{
				TrustedCA: &metal3api.ResourceReferenceWithKey{
					ResourceReference: metal3api.ResourceReference{
						Name: "new-ca",
						Kind: metal3api.ResourceKindConfigMap,
					},
				},
				TrustedCAName: "old-ca",
			},
			ExpectedError: "tls.trustedCA and tls.trustedCAName are both set but inconsistent",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.Scenario, func(t *testing.T) {
			err := validateCASettings(&tc.TLS)
			if tc.ExpectedError == "" {
				assert.NoError(t, err)
			} else {
				assert.ErrorContains(t, err, tc.ExpectedError)
			}
		})
	}
}

func TestResourcesValidate(t *testing.T) {
	testCases := []struct {
		Scenario      string
		Resources     Resources
		ExpectedError string
	}{
		{
			Scenario: "minimal valid resources",
			Resources: Resources{
				Ironic: &metal3api.Ironic{},
			},
		},
		{
			Scenario: "trustedCA secret with matching key",
			Resources: Resources{
				Ironic: &metal3api.Ironic{
					Spec: metal3api.IronicSpec{
						TLS: metal3api.TLS{
							TrustedCA: &metal3api.ResourceReferenceWithKey{
								ResourceReference: metal3api.ResourceReference{
									Name: "my-ca",
									Kind: metal3api.ResourceKindSecret,
								},
								Key: "ca.crt",
							},
						},
					},
				},
				TrustedCASecret: &corev1.Secret{
					Data: map[string][]byte{
						"ca.crt": []byte("cert-data"),
					},
				},
			},
		},
		{
			Scenario: "trustedCA secret with missing key",
			Resources: Resources{
				Ironic: &metal3api.Ironic{
					Spec: metal3api.IronicSpec{
						TLS: metal3api.TLS{
							TrustedCA: &metal3api.ResourceReferenceWithKey{
								ResourceReference: metal3api.ResourceReference{
									Name: "my-ca",
									Kind: metal3api.ResourceKindSecret,
								},
								Key: "missing-key",
							},
						},
					},
				},
				TrustedCASecret: &corev1.Secret{
					Data: map[string][]byte{
						"ca.crt": []byte("cert-data"),
					},
				},
			},
			ExpectedError: "does not contain the required key missing-key",
		},
		{
			Scenario: "trustedCA configmap with matching key",
			Resources: Resources{
				Ironic: &metal3api.Ironic{
					Spec: metal3api.IronicSpec{
						TLS: metal3api.TLS{
							TrustedCA: &metal3api.ResourceReferenceWithKey{
								ResourceReference: metal3api.ResourceReference{
									Name: "my-ca",
									Kind: metal3api.ResourceKindConfigMap,
								},
								Key: "ca-bundle.crt",
							},
						},
					},
				},
				TrustedCAConfigMap: &corev1.ConfigMap{
					Data: map[string]string{
						"ca-bundle.crt": "cert-data",
					},
				},
			},
		},
		{
			Scenario: "trustedCA configmap with missing key",
			Resources: Resources{
				Ironic: &metal3api.Ironic{
					Spec: metal3api.IronicSpec{
						TLS: metal3api.TLS{
							TrustedCA: &metal3api.ResourceReferenceWithKey{
								ResourceReference: metal3api.ResourceReference{
									Name: "my-ca",
									Kind: metal3api.ResourceKindConfigMap,
								},
								Key: "missing-key",
							},
						},
					},
				},
				TrustedCAConfigMap: &corev1.ConfigMap{
					Data: map[string]string{
						"ca-bundle.crt": "cert-data",
					},
				},
			},
			ExpectedError: "does not contain the required key missing-key",
		},
		{
			Scenario: "trustedCA with empty key skips key check",
			Resources: Resources{
				Ironic: &metal3api.Ironic{
					Spec: metal3api.IronicSpec{
						TLS: metal3api.TLS{
							TrustedCA: &metal3api.ResourceReferenceWithKey{
								ResourceReference: metal3api.ResourceReference{
									Name: "my-ca",
									Kind: metal3api.ResourceKindConfigMap,
								},
							},
						},
					},
				},
				TrustedCAConfigMap: &corev1.ConfigMap{
					Data: map[string]string{
						"ca-bundle.crt": "cert-data",
					},
				},
			},
		},
		{
			Scenario: "trustedCA without resource defaults to valid",
			Resources: Resources{
				Ironic: &metal3api.Ironic{
					Spec: metal3api.IronicSpec{
						TLS: metal3api.TLS{
							TrustedCA: &metal3api.ResourceReferenceWithKey{
								ResourceReference: metal3api.ResourceReference{
									Name: "my-ca",
									Kind: metal3api.ResourceKindConfigMap,
								},
								Key: "ca.crt",
							},
						},
					},
				},
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.Scenario, func(t *testing.T) {
			err := tc.Resources.Validate()
			if tc.ExpectedError == "" {
				assert.NoError(t, err)
			} else {
				assert.ErrorContains(t, err, tc.ExpectedError)
			}
		})
	}
}

func TestValidateProviderNetwork(t *testing.T) {
	testCases := []struct {
		Scenario      string
		Config        *metal3api.ProviderNetworkConfig
		ExpectedError string
	}{
		{
			Scenario: "access mode without allowedVLANs",
			Config: &metal3api.ProviderNetworkConfig{
				Mode:       metal3api.SwitchportModeAccess,
				NativeVLAN: 100,
			},
		},
		{
			Scenario: "access mode with allowedVLANs",
			Config: &metal3api.ProviderNetworkConfig{
				Mode:         metal3api.SwitchportModeAccess,
				NativeVLAN:   100,
				AllowedVLANs: []string{"100"},
			},
			ExpectedError: "allowedVLANs cannot be set in access mode",
		},
		{
			Scenario: "trunk mode with allowedVLANs",
			Config: &metal3api.ProviderNetworkConfig{
				Mode:         metal3api.SwitchportModeTrunk,
				NativeVLAN:   100,
				AllowedVLANs: []string{"100", "200"},
			},
		},
		{
			Scenario: "trunk mode with VLAN ranges",
			Config: &metal3api.ProviderNetworkConfig{
				Mode:         metal3api.SwitchportModeTrunk,
				NativeVLAN:   100,
				AllowedVLANs: []string{"200-210", "300", "400-500"},
			},
		},
		{
			Scenario: "trunk mode without allowedVLANs",
			Config: &metal3api.ProviderNetworkConfig{
				Mode:       metal3api.SwitchportModeTrunk,
				NativeVLAN: 100,
			},
			ExpectedError: "allowedVLANs required for trunk mode",
		},
		{
			Scenario: "hybrid mode with allowedVLANs",
			Config: &metal3api.ProviderNetworkConfig{
				Mode:         metal3api.SwitchportModeHybrid,
				NativeVLAN:   100,
				AllowedVLANs: []string{"100", "200", "300"},
			},
		},
		{
			Scenario: "hybrid mode without allowedVLANs",
			Config: &metal3api.ProviderNetworkConfig{
				Mode:       metal3api.SwitchportModeHybrid,
				NativeVLAN: 100,
			},
			ExpectedError: "allowedVLANs required for hybrid mode",
		},
		{
			Scenario: "invalid VLAN ID",
			Config: &metal3api.ProviderNetworkConfig{
				Mode:         metal3api.SwitchportModeTrunk,
				NativeVLAN:   100,
				AllowedVLANs: []string{"abc"},
			},
			ExpectedError: "is not a valid VLAN ID",
		},
		{
			Scenario: "VLAN ID out of range",
			Config: &metal3api.ProviderNetworkConfig{
				Mode:         metal3api.SwitchportModeTrunk,
				NativeVLAN:   100,
				AllowedVLANs: []string{"5000"},
			},
			ExpectedError: "VLAN ID 5000 is out of range",
		},
		{
			Scenario: "VLAN range reversed",
			Config: &metal3api.ProviderNetworkConfig{
				Mode:         metal3api.SwitchportModeTrunk,
				NativeVLAN:   100,
				AllowedVLANs: []string{"500-200"},
			},
			ExpectedError: "start (500) must be less than end (200)",
		},
		{
			Scenario: "VLAN range with invalid end",
			Config: &metal3api.ProviderNetworkConfig{
				Mode:         metal3api.SwitchportModeTrunk,
				NativeVLAN:   100,
				AllowedVLANs: []string{"100-9999"},
			},
			ExpectedError: "VLAN ID 9999 is out of range",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.Scenario, func(t *testing.T) {
			err := validateProviderNetwork(tc.Config)
			if tc.ExpectedError == "" {
				assert.NoError(t, err)
			} else {
				assert.ErrorContains(t, err, tc.ExpectedError)
			}
		})
	}
}

func TestValidateIronicPrometheusExporterFeatureGate(t *testing.T) {
	require.NoError(t, metal3api.CurrentFeatureGate.SetFromMap(map[string]bool{string(metal3api.FeaturePrometheusExporter): false}))
	t.Cleanup(func() {
		require.NoError(t, metal3api.CurrentFeatureGate.SetFromMap(map[string]bool{string(metal3api.FeaturePrometheusExporter): true}))
	})

	t.Run("enabled exporter rejected when gate is off", func(t *testing.T) {
		err := ValidateIronic(&metal3api.IronicSpec{
			PrometheusExporter: &metal3api.PrometheusExporter{Enabled: true},
		}, nil)
		assert.ErrorContains(t, err, "Prometheus exporter is disabled via feature gate")
	})

	t.Run("disabled exporter accepted when gate is off", func(t *testing.T) {
		err := ValidateIronic(&metal3api.IronicSpec{
			PrometheusExporter: &metal3api.PrometheusExporter{Enabled: false},
		}, nil)
		assert.NoError(t, err)
	})
}

func TestValidationWarnings(t *testing.T) {
	testCases := []struct {
		Scenario string
		TLS      metal3api.TLS
		Warning  bool
	}{
		{Scenario: "no TLS", Warning: true},
		{Scenario: "TLS disabled", TLS: metal3api.TLS{GenerateCertificate: ptr.To(false)}},
		{Scenario: "TLS generated", TLS: metal3api.TLS{GenerateCertificate: ptr.To(true)}},
		{Scenario: "user certificate", TLS: metal3api.TLS{CertificateName: "user-tls"}},
	}

	for _, tc := range testCases {
		t.Run(tc.Scenario, func(t *testing.T) {
			warnings := ValidationWarnings(&metal3api.IronicSpec{TLS: tc.TLS})
			if tc.Warning {
				assert.Equal(t, []string{"TLS will be enabled by default in a future release; set tls.generateCertificate to true to enable it now, or to false to keep plain HTTP"}, warnings)
			} else {
				assert.Empty(t, warnings)
			}
		})
	}
}

func TestValidateIronicGeneratedCertificateWithHA(t *testing.T) {
	require.NoError(t, metal3api.CurrentFeatureGate.SetFromMap(map[string]bool{string(metal3api.FeatureHighAvailability): true}))
	t.Cleanup(func() {
		require.NoError(t, metal3api.CurrentFeatureGate.SetFromMap(map[string]bool{string(metal3api.FeatureHighAvailability): false}))
	})

	spec := metal3api.IronicSpec{
		HighAvailability: true,
		Database:         &metal3api.Database{CredentialsName: "test", Host: "example.com", Name: "ironic"},
		TLS:              metal3api.TLS{GenerateCertificate: ptr.To(true)},
	}
	require.ErrorContains(t, ValidateIronic(&spec, nil), "tls.generateCertificate is not supported with highAvailability")

	// Still checked once the controller has filled in certificateName.
	spec.TLS.CertificateName = "test-tls"
	require.ErrorContains(t, ValidateIronic(&spec, &spec), "set it to false and provide tls.certificateName instead")

	spec.TLS.GenerateCertificate = ptr.To(false)
	require.NoError(t, ValidateIronic(&spec, &spec))
}

func TestCheckGeneratedCAUse(t *testing.T) {
	generatedLabels := map[string]string{LabelGeneratedCertificate: "true"}
	userSecret := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{Name: "user"},
		Data:       map[string][]byte{"ca.key": []byte("key")},
	}
	serverSecret := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{Name: "test-tls", Labels: generatedLabels},
		Data:       map[string][]byte{"tls.crt": []byte("cert"), "tls.key": []byte("key"), "ca.crt": []byte("cert")},
	}
	caSecret := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{Name: "test-tls-ca", Labels: generatedLabels},
		Data:       map[string][]byte{"ca.crt": []byte("cert"), "ca.key": []byte("key")},
	}

	require.NoError(t, CheckGeneratedCAUse(nil, userSecret, serverSecret))
	require.EqualError(t, CheckGeneratedCAUse(serverSecret, caSecret),
		"secret test-tls-ca contains the private key of a generated CA, use ca.crt from secret test-tls instead")
}
