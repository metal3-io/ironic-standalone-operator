/*
Copyright 2023.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package v1alpha1

import (
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

const (
	// ResourceKindConfigMap is the kind for ConfigMap resources.
	ResourceKindConfigMap = "ConfigMap"
	// ResourceKindSecret is the kind for Secret resources.
	ResourceKindSecret = "Secret"
)

var (
	VersionLatest = Version{}
	Version400    = Version{Major: 40, Minor: 0}
	Version390    = Version{Major: 39, Minor: 0}
	Version380    = Version{Major: 38, Minor: 0}
)

// SupportedVersions is a mapping of supported versions to container image tags.
// This mapping must be updated each time a new ironic-image branch is created.
// Also consider updating the version test(s) in test/suite_test.go to verify
// that the new version is installable and its API version matches
// expectations.
var SupportedVersions = map[Version]string{
	VersionLatest: "latest",
	Version400:    "release-40.0",
	Version390:    "release-39.0",
	Version380:    "release-38.0",
}

// Inspection defines inspection settings.
type Inspection struct {
	// Collectors is a list of inspection collectors to enable.
	// See https://docs.openstack.org/ironic-python-agent/latest/admin/how_it_works.html#inspection-data for details.
	// +optional
	Collectors []string `json:"collectors,omitempty"`

	// List of interfaces to inspect for VLANs.
	// This can be interface names (to collect all VLANs using LLDP) or pairs <interface>.<vlan ID>.
	// +optional
	VLANInterfaces []string `json:"vlanInterfaces,omitempty"`
}

// DHCPRange defines a single additional DHCP address range with per-range options.
// Each range is assigned an auto-generated dnsmasq tag `range_N`, where N is
// its 1-based position in the extraRanges list.
type DHCPRange struct {
	// NetworkCIDR is the CIDR of the provisioning network for this range.
	NetworkCIDR string `json:"networkCIDR"`

	// RangeBegin is the first IP that can be given to hosts. Must be inside NetworkCIDR.
	RangeBegin string `json:"rangeBegin"`

	// RangeEnd is the last IP that can be given to hosts. Must be inside NetworkCIDR.
	RangeEnd string `json:"rangeEnd"`

	// GatewayAddress is the IPv4 gateway advertised to clients in this range.
	// When unset, no router is advertised to this range. Must be inside
	// NetworkCIDR when set. IPv6 gateways are not supported here.
	// +optional
	GatewayAddress string `json:"gatewayAddress,omitempty"`
}

type DHCP struct {
	// DNSAddress is the IP address of the DNS server to pass to hosts via DHCP.
	// Must not be set together with ServeDNS.
	// +optional
	DNSAddress string `json:"dnsAddress,omitempty"`

	// ExtraRanges is a list of additional DHCP address ranges served alongside
	// the main range, e.g. for subnets reached via a DHCP relay. When set, the
	// main networkCIDR/rangeBegin/rangeEnd fields become optional: leave them
	// unset to serve only these ranges. Requires Ironic 37.0 or newer.
	// +optional
	ExtraRanges []DHCPRange `json:"extraRanges,omitempty"`

	// GatewayAddress is the IP address of the gateway to pass to hosts via DHCP.
	// It only applies to the main range: each ExtraRanges entry advertises a
	// router only when its own gatewayAddress is set.
	// +optional
	GatewayAddress string `json:"gatewayAddress,omitempty"`

	// Hosts is a set of DHCP host records to pass to dnsmasq.
	// Check the dnsmasq documentation on dhcp-host for an explanation of the format.
	// Each record must not contain control characters or ';', which joins the list
	// into one environment variable. The dnsmasq record syntax is not otherwise validated.
	// Most users will leave this unset.
	// +optional
	Hosts []string `json:"hosts,omitempty"`

	// Ignore is set of dnsmasq tags to ignore and not provide any DHCP.
	// Check the dnsmasq documentation on dhcp-ignore for an explanation of the format.
	// Each entry must not contain control characters or ',', which joins the list
	// into one environment variable. The dnsmasq tag syntax is not otherwise validated.
	// Most users will leave this unset.
	// +optional
	Ignore []string `json:"ignore,omitempty"`

	// NetworkCIDR is a CIDR of the provisioning network. Required unless
	// extraRanges is set, in which case it must be set together with
	// rangeBegin and rangeEnd or left unset to serve only extraRanges.
	// +optional
	NetworkCIDR string `json:"networkCIDR,omitempty"`

	// RangeBegin is the first IP that can be given to hosts. Must be inside NetworkCIDR.
	// Required unless extraRanges is set. Must be set together with networkCIDR and rangeEnd.
	// +optional
	RangeBegin string `json:"rangeBegin,omitempty"`

	// RangeEnd is the last IP that can be given to hosts. Must be inside NetworkCIDR.
	// Required unless extraRanges is set. Must be set together with networkCIDR and rangeBegin.
	// +optional
	RangeEnd string `json:"rangeEnd,omitempty"`

	// ServeDNS is set to true to pass the provisioning host as the DNS server on the provisioning network.
	// Must not be set together with DNSAddress.
	// +optional
	ServeDNS bool `json:"serveDNS,omitempty"`
}

// Ingress defines ingress resource for Ironic services.
type Ingress struct {
	// Annotations to be added to Ingress resource
	// +optional
	Annotations map[string]string `json:"annotations,omitempty"`

	// IngressClass of Ingress resource
	// +optional
	IngressClassName string `json:"ingressClassName,omitempty"`

	// Host is the fully qualified domain name of a network host.
	// This defines the hostname that the Ingress resource will route traffic for.
	// +optional
	Host string `json:"host,omitempty"`
}

type IPAddressManager string

const (
	IPAddressManagerNone       IPAddressManager = ""
	IPAddressManagerKeepalived IPAddressManager = "keepalived"
)

// KeepalivedIP defines a virtual IP address to be managed by Keepalived.
type KeepalivedIP struct {
	// IPAddress is the virtual IP address to manage.
	// +kubebuilder:validation:MinLength=1
	IPAddress string `json:"ipAddress"`

	// Interface is the Linux network interface on which to manage the IP.
	// +kubebuilder:validation:MinLength=1
	Interface string `json:"interface"`

	// Prefix is the prefix length of the IP address (e.g. 24 for a /24 subnet).
	// When not set, keepalived uses /32 for IPv4 and /128 for IPv6.
	// +kubebuilder:validation:Minimum=0
	// +kubebuilder:validation:Maximum=128
	// +optional
	Prefix *int32 `json:"prefix,omitempty"`
}

// KeepalivedConfig defines the Keepalived configuration for managing virtual IPs.
type KeepalivedConfig struct {
	// Enabled indicates whether Keepalived should be started to manage the virtual IP.
	// When enabled, the main ipAddress and interface from the networking configuration
	// are always included automatically.
	Enabled bool `json:"enabled"`

	// AdditionalVIPs is a list of additional virtual IPs to be managed by Keepalived,
	// beyond the main ipAddress/interface from the networking configuration.
	// Use this when you need Keepalived to manage IPs on additional network interfaces.
	// +optional
	AdditionalVIPs []KeepalivedIP `json:"additionalVIPs,omitempty"`
}

// Networking defines networking settings for Ironic.
type Networking struct {
	// APIPort is the public port used for Ironic.
	// +kubebuilder:default=6385
	// +kubebuilder:validation:Minimum=1
	// +optional
	APIPort int32 `json:"apiPort,omitempty"`

	// BindInterface makes Ironic API bound to only one interface.
	// Requires DisableHostNetwork to be false.
	// +optional
	BindInterface bool `json:"bindInterface,omitempty"`

	// DHCP is a configuration of DHCP for the network boot service (dnsmasq).
	// The service is only deployed when this is set.
	// This setting is currently incompatible with the highly available architecture.
	// Requires DisableHostNetwork to be false.
	DHCP *DHCP `json:"dhcp,omitempty"`

	// DisableHostNetwork disables the use of host networking for Ironic pods.
	// Disabling host networking makes network boot impossible.
	// This should only be used with virtual media deployments.
	// +kubebuilder:default=false
	// +optional
	DisableHostNetwork bool `json:"disableHostNetwork,omitempty"`

	// ExternalCallbackURL for Ironic API server.
	// Set this option when your Ironic API server is not directly accessible.
	// Setting this option, will override URL set by networking.ingress.host.
	// Must be set together with networking.imageServerExternalURL or networking.ingress
	// This should only be used with virtual media deployments.
	// Cannot be set at the same time with networking.externalIP.
	// +kubebuilder:validation:Format=uri
	// +optional
	ExternalCallbackURL string `json:"externalCallbackURL,omitempty"`

	// ExternalIP is used for accessing API and the image server from remote hosts.
	// This setting only applies to virtual media deployments. The IP will not be accessed from the cluster itself.
	// Cannot be set at the same time with networking.ingress, networking.externalCallbackURL, or networking.imageServerExternalURL.
	// +optional
	ExternalIP string `json:"externalIP,omitempty"`

	// ImageServerExternalURL is to set external HTTP URL for Image server.
	// Set this option when your image server is not directly accessible.
	// Setting this option, will override URL set by networking.ingress.host.
	// Must be set together with networking.externalCallbackURL or networking.ingress
	// Cannot be set at the same time with networking.externalIP.
	// This should only be used with virtual media deployments.
	// +kubebuilder:validation:Format=uri
	// +optional
	ImageServerExternalURL string `json:"imageServerExternalURL,omitempty"`

	// ImageServerPort is the public port used for serving images.
	// +kubebuilder:default=6180
	// +kubebuilder:validation:Minimum=1
	// +optional
	ImageServerPort int32 `json:"imageServerPort,omitempty"`

	// ImageServerTLSPort is the public port used for serving virtual media images over TLS.
	// +kubebuilder:default=6183
	// +kubebuilder:validation:Minimum=1
	// +optional
	ImageServerTLSPort int32 `json:"imageServerTLSPort,omitempty"`

	// Configure Ingress resource for Ironic services.
	// Set this option when you are planning to deploy Ironic in a public cluster and willing to use Ingress instead of IP address on the Host Network.
	// The API and the image server will be accessible via the hostname specified in the ingress configuration.
	// This should only be used with virtual media deployments.
	// Cannot be set at the same time with networking.externalIP.
	// +optional
	Ingress *Ingress `json:"ingress,omitempty"`

	// Interface is a Linux network device to listen on.
	// Detected from IPAddress if missing.
	// Requires DisableHostNetwork to be false.
	// +optional
	Interface string `json:"interface,omitempty"`

	// IPAddress is the main IP address to listen on and use for communication.
	// Detected from Interface if missing. Cannot be provided for a highly available architecture.
	// Requires DisableHostNetwork to be false.
	// +optional
	IPAddress string `json:"ipAddress,omitempty"`

	// Configures the way the provided IP address will be managed on the provided interface.
	// By default, the IP address is expected to be already present.
	// Use "keepalived" to start a Keepalived container managing the IP address.
	// Warning: keepalived is not compatible with the highly available architecture.
	//
	// Deprecated: Use the keepalived field instead.
	// +kubebuilder:validation:Enum="";keepalived
	// +optional
	IPAddressManager IPAddressManager `json:"ipAddressManager,omitempty"`

	// Keepalived configures Keepalived to manage virtual IPs on the specified interfaces.
	// When enabled, a Keepalived container will be started to manage the main ipAddress
	// on the main interface, plus any additional VIPs listed in additionalVIPs.
	// Cannot be used together with ipAddressManager.
	// Requires DisableHostNetwork to be false.
	// Warning: keepalived is not compatible with the highly available architecture.
	// +optional
	Keepalived *KeepalivedConfig `json:"keepalived,omitempty"`

	// MACAddresses can be provided to make the start script pick the interface matching any of these addresses.
	// Only set if no other options can be used.
	// Requires DisableHostNetwork to be false.
	// +optional
	MACAddresses []string `json:"macAddresses,omitempty"`

	// PrometheusExporterPort is the port used for the Ironic Prometheus Exporter metrics endpoint.
	// Only used when spec.prometheusExporter.enabled is true.
	// +kubebuilder:default=9608
	// +kubebuilder:validation:Minimum=1
	// +optional
	PrometheusExporterPort int32 `json:"prometheusExporterPort,omitempty"`

	// RPCPort is the internal RPC port used for Ironic.
	// Only change this if the default value causes a conflict on your deployment.
	// +kubebuilder:default=6189
	// +kubebuilder:validation:Minimum=1
	// +optional
	RPCPort int32 `json:"rpcPort,omitempty"`
}

// CPUArchitecture represents a CPU architecture supported by IPA.
// +kubebuilder:validation:Enum="";x86_64;aarch64
type CPUArchitecture string

const (
	ArchX86_64  CPUArchitecture = "x86_64"
	ArchAarch64 CPUArchitecture = "aarch64"
)

// AgentImages defines a single IPA (Ironic Python Agent) image configuration.
type AgentImages struct {
	// Kernel is the URL of the IPA kernel image.
	// Supported schemes: file://, http://, https://, oci://.
	// file:// URLs must use absolute paths (e.g. "file:///shared/html/images/ironic-python-agent.kernel").
	// +kubebuilder:validation:Format=uri
	Kernel string `json:"kernel"`

	// Initramfs is the URL of the IPA initramfs/ramdisk image.
	// Supported schemes: file://, http://, https://, oci://.
	// file:// URLs must use absolute paths (e.g. "file:///shared/html/images/ironic-python-agent.initramfs").
	// +kubebuilder:validation:Format=uri
	Initramfs string `json:"initramfs"`

	// Architecture is the target CPU architecture.
	// When empty, sets the default DEPLOY_KERNEL_URL/DEPLOY_RAMDISK_URL.
	// +optional
	Architecture CPUArchitecture `json:"architecture,omitempty"`
}

// DeployRamdisk defines IPA ramdisk settings.
type DeployRamdisk struct {
	// DisableDownloader tells the operator not to start the IPA downloader as the init container.
	// The user will be responsible for providing the right image to BareMetal Operator.
	// +optional
	DisableDownloader bool `json:"disableDownloader,omitempty"`

	// ExtraKernelParams is a string with kernel parameters to pass to the provisioning/inspection ramdisk.
	// Will not take effect if the host uses a pre-built ISO (either through its PreprovisioningImage or via the DEPLOY_ISO_URL baremetal-operator parameter).
	// +optional
	ExtraKernelParams string `json:"extraKernelParams,omitempty"`

	// SSHKey is the contents of the public key to inject into the ramdisk for debugging purposes.
	// +optional
	SSHKey string `json:"sshKey,omitempty"`
}

// TLS defines the TLS settings.
type TLS struct {
	// BMCCA is a reference to a ConfigMap or Secret containing the CA certificate(s)
	// to use when validating TLS connections to BMCs.
	// Supported in Ironic 32.0 or newer.
	// +optional
	BMCCA *ResourceReference `json:"bmcCA,omitempty"`

	// BMCCAName is a reference to the secret with the CA certificate(s)
	// to use when validating TLS connections to BMC's.
	// Supported in Ironic 32.0 or newer.
	//
	// Deprecated: Use BMCCA instead. This field will be removed in a future release.
	// +optional
	BMCCAName string `json:"bmcCAName,omitempty"`

	// CertificateName is a reference to the secret with the TLS certificate.
	// Must contains both the certificate and the private key parts.
	// +optional
	CertificateName string `json:"certificateName,omitempty"`

	// TrustedCA is a reference to a ConfigMap or Secret containing the CA certificate(s)
	// to use when validating TLS connections to image servers and other services.
	// The resource should contain one or more CA certificates in PEM format.
	// +optional
	TrustedCA *ResourceReferenceWithKey `json:"trustedCA,omitempty"`

	// TrustedCAName is a reference to the configmap with the CA certificate(s)
	// to use when validating TLS connections to image servers and other services.
	// The configmap should contain one or more CA certificates in PEM format.
	// If the configmap contains multiple keys, only the first key will be used and
	// a warning will be logged.
	//
	// Deprecated: Use TrustedCA instead. This field will be removed in a future release.
	// +optional
	TrustedCAName string `json:"trustedCAName,omitempty"`

	// DisableVirtualMediaTLS turns off TLS on the virtual media server,
	// which may be required for hardware that cannot accept HTTPS links.
	// +optional
	DisableVirtualMediaTLS bool `json:"disableVirtualMediaTLS,omitempty"`

	// InsecureRPC disables TLS validation for the internal RPC.
	// Without it, the certificate must be valid for all IP addresses on
	// which Ironic replicas may end up running.
	// Has no effect when HighAvailability is false and requires the
	// HighAvailability feature gate to be set.
	// +optional
	InsecureRPC *bool `json:"insecureRPC,omitempty"`
}

// SwitchportMode defines the switchport mode for network interfaces.
type SwitchportMode string

const (
	// SwitchportModeAccess sets the interface to access mode (single VLAN).
	SwitchportModeAccess SwitchportMode = "access"
	// SwitchportModeTrunk sets the interface to trunk mode (multiple VLANs).
	SwitchportModeTrunk SwitchportMode = "trunk"
	// SwitchportModeHybrid sets the interface to hybrid mode (access + trunk).
	SwitchportModeHybrid SwitchportMode = "hybrid"
)

// ProviderNetworkType defines the type of provider network.
type ProviderNetworkType string

const (
	ProviderNetworkIdle         ProviderNetworkType = "idle"
	ProviderNetworkInspection   ProviderNetworkType = "inspection"
	ProviderNetworkCleaning     ProviderNetworkType = "cleaning"
	ProviderNetworkRescuing     ProviderNetworkType = "rescuing"
	ProviderNetworkServicing    ProviderNetworkType = "servicing"
	ProviderNetworkProvisioning ProviderNetworkType = "provisioning"
)

// ProviderNetworkConfig defines the network configuration for Ironic service operations.
type ProviderNetworkConfig struct {
	// Type specifies which provider network this configuration applies to.
	// +kubebuilder:validation:Enum=idle;inspection;cleaning;rescuing;servicing;provisioning
	Type ProviderNetworkType `json:"type"`

	// Mode specifies the switch port mode for service operations.
	// Hybrid mode requires Ironic 40.0 or newer.
	// +kubebuilder:validation:Enum=access;trunk;hybrid
	// +kubebuilder:default=access
	Mode SwitchportMode `json:"mode"`

	// NativeVLAN specifies the native VLAN ID for service operations
	// +kubebuilder:validation:Minimum=1
	// +kubebuilder:validation:Maximum=4094
	NativeVLAN int32 `json:"nativeVLAN"`

	// AllowedVLANs specifies the list of allowed VLANs for trunk/hybrid modes.
	// Each entry can be a single VLAN ID (e.g., "100") or a range (e.g., "100-200").
	// +optional
	AllowedVLANs []string `json:"allowedVLANs,omitempty"`

	// MTU defines the MTU to be applied to the switch port configuration.
	// Requires Ironic 40.0 or newer.
	// +kubebuilder:validation:Minimum=1280
	// +kubebuilder:validation:Maximum=9216
	// +optional
	MTU int32 `json:"mtu,omitempty"`
}

// NetworkingService defines configuration for the Ironic Networking Service.
type NetworkingService struct {
	// Enabled enables the Ironic Networking Service integration
	// +kubebuilder:default=false
	// +optional
	Enabled bool `json:"enabled"`

	// ProviderNetworks defines the provider network configurations for Ironic
	ProviderNetworks []ProviderNetworkConfig `json:"providerNetworks,omitempty"`

	// SwitchConfigSecretName optionally specifies the name of the secret containing
	// switch configuration. If not specified, defaults to "<ironic-name>-switch-config".
	// The secret must have the environment label to be used by the operator.
	// The operator creates an empty secret if it does not exist, and the Baremetal
	// Operator populates it from BareMetalSwitch CRDs.
	// +optional
	SwitchConfigSecretName string `json:"switchConfigSecretName,omitempty"`

	// SwitchCredentialsSecretName optionally specifies the name of the secret containing
	// additional switch credentials (e.g., SSH private keys for switches using publickey
	// authentication). If not specified, defaults to "<ironic-name>-switch-credentials".
	// The secret must have the environment label to be used by the operator.
	// The operator creates an empty secret if it does not exist, and the Baremetal
	// Operator populates it from BareMetalSwitch CRDs.
	// +optional
	SwitchCredentialsSecretName string `json:"switchCredentialsSecretName,omitempty"`
}

type Images struct {
	// DeployRamdiskBranch is the branch of IPA to download. The main branch is used by default.
	// Not used if deployRamdisk.disableDownloader is true.
	// +optional
	DeployRamdiskBranch string `json:"deployRamdiskBranch,omitempty"`

	// DeployRamdiskDownloader is the image to be used at pod initialization to download the IPA ramdisk.
	// Not used if deployRamdisk.disableDownloader is true.
	// +optional
	DeployRamdiskDownloader string `json:"deployRamdiskDownloader,omitempty"`

	// Ironic is the Ironic image (including httpd).
	// +optional
	Ironic string `json:"ironic,omitempty"`

	// Keepalived is the Keepalived image.
	// Not used if networking.ipAddressManager is not set to keepalived.
	// +optional
	Keepalived string `json:"keepalived,omitempty"`
}

// ExtraConfig allows overriding any Ironic configuration options.
// See the entire listing of available options in the Ironic documentation:
// https://docs.openstack.org/ironic/latest/configuration/config.html
// (note that some options may not be available in earlier releases).
//
// Warning: modifying arbitrary options may cause your Ironic installation to
// fail or misbehave. Do not modify anything you don't understand well.
type ExtraConfig struct {
	// The group that config belongs to.
	// +optional
	Group string `json:"group,omitempty"`

	// The name of the config.
	// +optional
	Name string `json:"name,omitempty"`

	// The value of the config.
	// +optional
	Value string `json:"value,omitempty"`
}

// Database is a reference to a MariaDB database to use.
type Database struct {
	// Name of a secret with database credentials.
	CredentialsName string `json:"credentialsName"`

	// IP address or host name of the database instance.
	Host string `json:"host"`

	// Database name.
	Name string `json:"name"`

	// Name of a secret with the a TLS certificate or a CA for verifying the database host.
	// If unset, Ironic will request an unencrypted connections, which is insecure,
	// and the server configuration may forbid it.
	// +optional
	TLSCertificateName string `json:"tlsCertificateName,omitempty"`
}

// ContainerOverrideMode defines how override containers are applied to existing containers.
// +kubebuilder:validation:Enum=replace;merge
type ContainerOverrideMode string

const (
	// ContainerOverrideModeReplace replaces an existing container with the override container of the same name.
	ContainerOverrideModeReplace ContainerOverrideMode = "replace"
	// ContainerOverrideModeMerge merges the override container into the existing container of the same name.
	ContainerOverrideModeMerge ContainerOverrideMode = "merge"
)

type Overrides struct {
	// Extra annotations to add to each pod (including upgrade jobs).
	// +optional
	Annotations map[string]string `json:"annotations,omitempty"`

	// AgentImages overrides the default IPA images with custom per-architecture images.
	// Consider setting deployRamdisk.disableDownloader=true when using custom images.
	// +optional
	AgentImages []AgentImages `json:"agentImages,omitempty"`

	// ContainerOverrideMode defines how containers and init containers whose name
	// matches an existing container are applied.
	// With `replace` (the default), the override container replaces the existing one.
	// With `merge`, the override container is merged into the existing one:
	// image, command, args, workingDir, imagePullPolicy, terminationMessagePath and
	// terminationMessagePolicy replace the existing values when not empty;
	// securityContext, probes, lifecycle and restartPolicy replace them when set;
	// resources, resizePolicy and restartPolicyRules replace them when not empty;
	// stdin, stdinOnce and tty can only be turned on; env and ports are merged by
	// name, volumeMounts by mountPath and volumeDevices by devicePath, replacing
	// matching items and appending new ones; envFrom is appended.
	// Container overrides only apply to the main Ironic pod, not to upgrade jobs.
	// +kubebuilder:default=replace
	// +optional
	ContainerOverrideMode ContainerOverrideMode `json:"containerOverrideMode,omitempty"`

	// Containers to append to the main Ironic pod.
	// If a container name matches an existing container, the existing container is
	// replaced or merged, depending on ContainerOverrideMode.
	// +optional
	Containers []corev1.Container `json:"containers,omitempty"`

	// HttpdLivenessProbe overrides the httpd container liveness probe.
	// +optional
	HttpdLivenessProbe *corev1.Probe `json:"httpdLivenessProbe,omitempty"`

	// HttpdReadinessProbe overrides the httpd container readiness probe.
	// +optional
	HttpdReadinessProbe *corev1.Probe `json:"httpdReadinessProbe,omitempty"`

	// InitContainers to append to the main Ironic pod.
	// If a container name matches an existing init container, the existing init container is
	// replaced or merged, depending on ContainerOverrideMode.
	// +optional
	InitContainers []corev1.Container `json:"initContainers,omitempty"`

	// Extra labels to add to each pod (including upgrade jobs).
	// +optional
	Labels map[string]string `json:"labels,omitempty"`

	// Tolerations to add to each pod (including upgrade jobs), e.g. to allow scheduling on control plane nodes.
	// +optional
	Tolerations []corev1.Toleration `json:"tolerations,omitempty"`

	// Volumes to add to the main Ironic pod (and upgrade jobs).
	// Use this together with volumeMounts on overridden containers to mount
	// additional ConfigMaps, Secrets or PersistentVolumeClaims.
	// If a volume name matches an existing volume, the existing volume is replaced.
	// +optional
	Volumes []corev1.Volume `json:"volumes,omitempty"`
}

// PrometheusExporter defines configuration for Prometheus metrics export.
type PrometheusExporter struct {
	// DisableServiceMonitor controls whether a ServiceMonitor resource is created.
	// Set to true if your cluster does not have prometheus-operator installed,
	// or when you want to run the exporter but manage Prometheus configuration manually.
	//
	// Must be set to true for a highly available deployment. In this case, every replica
	// provides different metrics, which must be aggregated on the consumer side.
	// +optional
	DisableServiceMonitor bool `json:"disableServiceMonitor,omitempty"`

	// Enabled controls whether sensor data collection and metrics export is active.
	// When true, configures Ironic to collect sensor data and deploys the
	// ironic-prometheus-exporter container.
	// Requires the PrometheusExporter feature gate to be set.
	Enabled bool `json:"enabled"`

	// BindAddress is the IP address the metrics endpoint listens on.
	// Defaults to "0.0.0.0" to listen on all interfaces.
	//
	// Can be set to a specific IP address (e.g. the provisioning network IP)
	// to limit exposure to a particular network interface, or to "127.0.0.1"
	// to restrict access to the local host only (note: this makes
	// ServiceMonitor-based scraping impossible).
	// +kubebuilder:default="0.0.0.0"
	// +optional
	BindAddress string `json:"bindAddress,omitempty"`

	// SensorCollectionInterval defines how often (in seconds) sensor data
	// is collected from BMCs using Ironic. Must be at least 60 seconds.
	// +kubebuilder:default=60
	// +kubebuilder:validation:Minimum=60
	// +optional
	SensorCollectionInterval int `json:"sensorCollectionInterval,omitempty"`
}

// IronicSpec defines the desired state of Ironic.
type IronicSpec struct {
	// APICredentialsName is a reference to the secret with Ironic API credentials.
	// A new secret will be created if this field is empty.
	// +optional
	APICredentialsName string `json:"apiCredentialsName,omitempty"`

	// Database is a reference to a MariaDB database to use for persisting Ironic data.
	// Must be provided for a highly available architecture, optional otherwise.
	// If missing, a local SQLite database will be used, and the Ironic state will be reset on each pod restart.
	// +optional
	Database *Database `json:"database,omitempty"`

	// DeployRamdisk defines settings for the provisioning/inspection ramdisk based on Ironic Python Agent.
	// +optional
	DeployRamdisk DeployRamdisk `json:"deployRamdisk,omitempty"`

	// ExtraConfig allows overriding any Ironic configuration options.
	// +optional
	ExtraConfig []ExtraConfig `json:"extraConfig,omitempty"`

	// HighAvailability causes Ironic to be deployed as a DaemonSet on control plane nodes instead of a deployment with 1 replica.
	// Requires database to be installed and linked in the Database field.
	// DHCP support is not yet implemented in the highly available architecture.
	// Requires the HighAvailability feature gate to be set.
	// +optional
	HighAvailability bool `json:"highAvailability,omitempty"`

	// Images is a collection of container images to deploy from.
	// +optional
	Images Images `json:"images,omitempty"`

	// Inspection defines inspection settings.
	// +optional
	Inspection Inspection `json:"inspection,omitempty"`

	// Networking defines networking settings for Ironic.
	// +optional
	Networking Networking `json:"networking,omitempty"`

	// NetworkingService provides configuration for the Ironic Networking Service
	// +optional
	NetworkingService *NetworkingService `json:"networkingService,omitempty"`

	// NodeSelector is a selector which must be true for the Ironic pod to fit on a node.
	// Selector which must match a node's labels for the vmi to be scheduled on that node.
	// More info: https://kubernetes.io/docs/concepts/configuration/assign-pod-node/
	// +optional
	NodeSelector map[string]string `json:"nodeSelector,omitempty"`

	// Overrides for the generated Deployment or Daemon Set.
	// EXPERIMENTAL: requires feature gate Overrides.
	// +optional
	Overrides *Overrides `json:"overrides,omitempty"`

	// PrometheusExporter configures sensor data collection and Prometheus metrics export.
	// When enabled, this configures Ironic to collect sensor data and deploys the
	// ironic-prometheus-exporter container.
	// Requires the PrometheusExporter feature gate to be set.
	// +optional
	PrometheusExporter *PrometheusExporter `json:"prometheusExporter,omitempty"`

	// TLS defines TLS-related settings for various network interactions.
	// +optional
	TLS TLS `json:"tls,omitempty"`

	// Version is the version of Ironic to be installed.
	// Must be either "latest" or a MAJOR.MINOR pair, e.g. "27.0".
	// The default version depends on the operator branch.
	// +optional
	Version string `json:"version,omitempty"`
}

// IronicStatus defines the observed state of Ironic.
type IronicStatus struct {
	// Conditions describe the state of the Ironic deployment.
	// +patchMergeKey=type
	// +patchStrategy=merge
	// +listType=map
	// +listMapKey=type
	// +optional
	Conditions []metav1.Condition `json:"conditions,omitempty" patchStrategy:"merge" patchMergeKey:"type" protobuf:"bytes,1,rep,name=conditions"`

	// RequestedVersion identifies which version of Ironic was last requested.
	RequestedVersion string `json:"requestedVersion,omitempty"`

	// InstalledVersion identifies which version of Ironic was installed.
	// +optional
	InstalledVersion string `json:"installedVersion,omitempty"`
}

//+kubebuilder:object:root=true
//+kubebuilder:subresource:status
//+kubebuilder:printcolumn:name="Requested Version",type="string",JSONPath=".status.requestedVersion",description="Currently requested version",priority=1
//+kubebuilder:printcolumn:name="Installed Version",type="string",JSONPath=".status.installedVersion",description="Currently installed version"
//+kubebuilder:printcolumn:name="Ready",type="string",JSONPath=`.status.conditions[?(@.type=="Ready")].status`,description="Is ready"

// Ironic is the Schema for the ironics API.
type Ironic struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   IronicSpec   `json:"spec,omitempty"`
	Status IronicStatus `json:"status,omitempty"`
}

// IsNetworkingServiceEnabled returns true if the networking service is configured and enabled.
func (i *Ironic) IsNetworkingServiceEnabled() bool {
	return i.Spec.NetworkingService != nil && i.Spec.NetworkingService.Enabled
}

//+kubebuilder:object:root=true

// IronicList contains a list of Ironic.
type IronicList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []Ironic `json:"items"`
}

func init() {
	objectTypes = append(objectTypes, &Ironic{}, &IronicList{})
}
