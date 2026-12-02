package ironic

import (
	"crypto/x509"
	"encoding/pem"
	"net"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	metal3api "github.com/metal3-io/ironic-standalone-operator/api/v1alpha1"
)

func newCertificateTestIronic(networking metal3api.Networking) *metal3api.Ironic {
	return &metal3api.Ironic{
		ObjectMeta: metav1.ObjectMeta{Name: "test", Namespace: "test-ns", UID: "test-uid"},
		Spec:       metal3api.IronicSpec{Networking: networking},
	}
}

func parseIPs(addresses ...string) []net.IP {
	result := make([]net.IP, 0, len(addresses))
	for _, addr := range addresses {
		result = append(result, net.ParseIP(addr))
	}
	return normalizeIPs(result)
}

func TestCheckCertificateGeneration(t *testing.T) {
	testCases := []struct {
		Scenario      string
		Ironic        metal3api.IronicSpec
		ExpectedError string
	}{
		{
			Scenario:      "no address",
			ExpectedError: "tls.generateCertificate requires networking.ipAddress",
		},
		{
			Scenario: "interface only",
			Ironic: metal3api.IronicSpec{
				Networking: metal3api.Networking{Interface: "eth0"},
			},
			ExpectedError: "tls.generateCertificate requires networking.ipAddress",
		},
		{
			Scenario: "ipAddress",
			Ironic: metal3api.IronicSpec{
				Networking: metal3api.Networking{IPAddress: "fd00::2"},
			},
		},
		{
			Scenario: "externalIP",
			Ironic: metal3api.IronicSpec{
				Networking: metal3api.Networking{ExternalIP: "192.0.2.1"},
			},
		},
		{
			Scenario: "ingress",
			Ironic: metal3api.IronicSpec{
				Networking: metal3api.Networking{Ingress: &metal3api.Ingress{Host: "ironic.example.com"}},
			},
		},
		{
			Scenario: "external URLs",
			Ironic: metal3api.IronicSpec{
				Networking: metal3api.Networking{
					ExternalCallbackURL:    "https://ironic.example.com:6385",
					ImageServerExternalURL: "https://ironic.example.com:6183",
				},
			},
		},
		{
			Scenario: "ingress without host",
			Ironic: metal3api.IronicSpec{
				Networking: metal3api.Networking{Ingress: &metal3api.Ingress{}},
			},
			ExpectedError: "tls.generateCertificate requires networking.ipAddress",
		},
		{
			Scenario: "scoped IPv6 address",
			Ironic: metal3api.IronicSpec{
				Networking: metal3api.Networking{IPAddress: "fe80::1%eth0"},
			},
			ExpectedError: "does not support scoped IPv6 address fe80::1%eth0",
		},
		{
			Scenario: "scoped IPv6 address in a URL",
			Ironic: metal3api.IronicSpec{
				Networking: metal3api.Networking{
					ExternalCallbackURL:    "https://[fe80::1%25eth0]:6385",
					ImageServerExternalURL: "https://[fe80::1%25eth0]:6183",
				},
			},
			ExpectedError: "does not support scoped IPv6 address fe80::1%eth0",
		},
		{
			Scenario: "high availability",
			Ironic: metal3api.IronicSpec{
				HighAvailability: true,
			},
			ExpectedError: "not supported with highAvailability",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.Scenario, func(t *testing.T) {
			err := CheckCertificateGeneration(&tc.Ironic)
			if tc.ExpectedError == "" {
				require.NoError(t, err)
			} else {
				require.ErrorContains(t, err, tc.ExpectedError)
			}
		})
	}
}

func TestCertificateSANs(t *testing.T) {
	testCases := []struct {
		Scenario    string
		Networking  metal3api.Networking
		Domain      string
		Networking2 bool
		DNSNames    []string
		IPs         []string
	}{
		{
			Scenario: "defaults",
			DNSNames: []string{"localhost", "test.test-ns.svc"},
			IPs:      []string{"127.0.0.1", "::1"},
		},
		{
			Scenario:   "IPv4 with domain",
			Networking: metal3api.Networking{IPAddress: "192.168.0.2"},
			Domain:     "cluster.local",
			DNSNames:   []string{"localhost", "test.test-ns.svc", "test.test-ns.svc.cluster.local"},
			IPs:        []string{"127.0.0.1", "192.168.0.2", "::1"},
		},
		{
			Scenario:   "IPv6 with external IP",
			Networking: metal3api.Networking{IPAddress: "FD00::2", ExternalIP: "2001:db8::1"},
			DNSNames:   []string{"localhost", "test.test-ns.svc"},
			IPs:        []string{"127.0.0.1", "::1", "2001:db8::1", "fd00::2"},
		},
		{
			Scenario: "URLs with ports and brackets",
			Networking: metal3api.Networking{
				Ingress:                &metal3api.Ingress{Host: "Ironic.Example.com"},
				ExternalCallbackURL:    "https://[2001:db8::5]:6385",
				ImageServerExternalURL: "https://images.example.com.:6183/path",
			},
			DNSNames: []string{"images.example.com", "ironic.example.com", "localhost", "test.test-ns.svc"},
			IPs:      []string{"127.0.0.1", "::1", "2001:db8::5"},
		},
		{
			Scenario: "duplicate DNS names",
			Networking: metal3api.Networking{
				Ingress:                &metal3api.Ingress{Host: "ironic.example.com"},
				ExternalCallbackURL:    "https://IRONIC.example.com.:6385",
				ImageServerExternalURL: "https://localhost:6183",
			},
			DNSNames: []string{"ironic.example.com", "localhost", "test.test-ns.svc"},
			IPs:      []string{"127.0.0.1", "::1"},
		},
		{
			Scenario: "keepalived",
			Networking: metal3api.Networking{
				IPAddress: "192.168.0.2",
				Keepalived: &metal3api.KeepalivedConfig{
					Enabled: true,
					AdditionalVIPs: []metal3api.KeepalivedIP{
						{IPAddress: "10.0.0.5", Interface: "eth1"},
						{IPAddress: "192.168.0.2", Interface: "eth2"},
					},
				},
			},
			DNSNames: []string{"localhost", "test.test-ns.svc"},
			IPs:      []string{"10.0.0.5", "127.0.0.1", "192.168.0.2", "::1"},
		},
		{
			Scenario:    "networking service",
			Domain:      ".example.local",
			Networking2: true,
			DNSNames: []string{
				"localhost",
				"test-networking-service.test-ns.svc", "test-networking-service.test-ns.svc.example.local",
				"test.test-ns.svc", "test.test-ns.svc.example.local",
			},
			IPs: []string{"127.0.0.1", "::1"},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.Scenario, func(t *testing.T) {
			ironic := newCertificateTestIronic(tc.Networking)
			if tc.Networking2 {
				ironic.Spec.NetworkingService = &metal3api.NetworkingService{Enabled: true}
			}

			dnsNames, ips := CertificateSANs(ironic, tc.Domain)
			assert.Equal(t, tc.DNSNames, dnsNames)
			assert.Equal(t, parseIPs(tc.IPs...), ips)
		})
	}
}

func newTestCA(t *testing.T, ironic *metal3api.Ironic, now time.Time) *corev1.Secret {
	t.Helper()
	caSecret := NewGeneratedSecret(ironic, GeneratedCASecretName(ironic), corev1.SecretTypeOpaque)
	reason, err := UpdateCASecret(caSecret, ironic, now)
	require.NoError(t, err)
	require.NotEmpty(t, reason)
	return caSecret
}

func parseServerCertificate(t *testing.T, secret *corev1.Secret) *x509.Certificate {
	t.Helper()
	block, _ := pem.Decode(secret.Data[corev1.TLSCertKey])
	require.NotNil(t, block)
	cert, err := x509.ParseCertificate(block.Bytes)
	require.NoError(t, err)
	return cert
}

func TestGenerateCertificates(t *testing.T) {
	now := time.Now()
	ironic := newCertificateTestIronic(metal3api.Networking{IPAddress: "fd00::2"})
	caSecret := newTestCA(t, ironic, now)

	secret := NewGeneratedSecret(ironic, GeneratedTLSSecretName(ironic), corev1.SecretTypeTLS)
	dnsNames, ips := CertificateSANs(ironic, "cluster.local")
	reason, err := UpdateServerCertificate(secret, caSecret, dnsNames, ips, now)
	require.NoError(t, err)
	assert.NotEmpty(t, reason)

	assert.NotContains(t, secret.Data, caKeyKey)
	assert.Equal(t, caSecret.Data[caCertKey], secret.Data[caCertKey])

	cert := parseServerCertificate(t, secret)
	assert.Equal(t, dnsNames, cert.DNSNames)
	assert.True(t, cert.NotAfter.After(now.Add(certificateValidity-time.Minute)))
	assert.Equal(t, x509.KeyUsageDigitalSignature, cert.KeyUsage)
	assert.Equal(t, []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}, cert.ExtKeyUsage)

	roots := x509.NewCertPool()
	require.True(t, roots.AppendCertsFromPEM(secret.Data[corev1.TLSCertKey]))
	for _, host := range []string{"test.test-ns.svc", "test.test-ns.svc.cluster.local", "fd00::2", "127.0.0.1"} {
		_, err = cert.Verify(x509.VerifyOptions{Roots: roots, DNSName: host})
		require.NoError(t, err, host)
	}
	_, err = cert.Verify(x509.VerifyOptions{Roots: roots, DNSName: "other.test-ns.svc"})
	require.Error(t, err)

	renewed := secret.DeepCopy()
	renewed.Data = nil
	_, err = UpdateServerCertificate(renewed, caSecret, dnsNames, ips, now)
	require.NoError(t, err)
	_, err = parseServerCertificate(t, renewed).Verify(x509.VerifyOptions{Roots: roots, DNSName: "test.test-ns.svc"})
	require.NoError(t, err)
}

func TestServerCertificateValidityCappedByCA(t *testing.T) {
	now := time.Now()
	ironic := newCertificateTestIronic(metal3api.Networking{IPAddress: "192.168.0.2"})
	caSecret := newTestCA(t, ironic, now.Add(-caValidity+certificateValidity/2))
	caCert, _, err := parseKeyPair(caSecret.Data[caCertKey], caSecret.Data[caKeyKey])
	require.NoError(t, err)

	secret := NewGeneratedSecret(ironic, GeneratedTLSSecretName(ironic), corev1.SecretTypeTLS)
	dnsNames, ips := CertificateSANs(ironic, "")
	_, err = UpdateServerCertificate(secret, caSecret, dnsNames, ips, now)
	require.NoError(t, err)
	assert.Equal(t, caCert.NotAfter, parseServerCertificate(t, secret).NotAfter)
}

func TestUpdateCASecret(t *testing.T) {
	now := time.Now()
	ironic := newCertificateTestIronic(metal3api.Networking{})
	valid := newTestCA(t, ironic, now)
	other := newTestCA(t, ironic, now)

	testCases := []struct {
		Scenario string
		Data     map[string][]byte
		Now      time.Time
		Reason   string
	}{
		{
			Scenario: "valid",
			Data:     valid.Data,
			Now:      now,
		},
		{
			Scenario: "empty",
			Now:      now,
			Reason:   "invalid CA",
		},
		{
			Scenario: "garbage",
			Data:     map[string][]byte{caCertKey: []byte("banana"), caKeyKey: []byte("banana")},
			Now:      now,
			Reason:   "invalid CA",
		},
		{
			Scenario: "key mismatch",
			Data:     map[string][]byte{caCertKey: valid.Data[caCertKey], caKeyKey: other.Data[caKeyKey]},
			Now:      now,
			Reason:   "invalid CA",
		},
		{
			Scenario: "expires within a year",
			Data:     valid.Data,
			Now:      now.Add(caValidity - certificateValidity + time.Hour),
			Reason:   "CA expires soon",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.Scenario, func(t *testing.T) {
			secret := NewGeneratedSecret(ironic, GeneratedCASecretName(ironic), corev1.SecretTypeOpaque)
			for key, value := range tc.Data {
				secret.Data[key] = value
			}

			reason, err := UpdateCASecret(secret, ironic, tc.Now)
			require.NoError(t, err)
			assert.Contains(t, reason, tc.Reason)
			if tc.Reason == "" {
				assert.Equal(t, valid.Data, secret.Data)
			} else {
				assert.Empty(t, checkCA(secret, tc.Now))
			}
		})
	}
}

func TestUpdateServerCertificate(t *testing.T) {
	now := time.Now()
	ironic := newCertificateTestIronic(metal3api.Networking{IPAddress: "192.168.0.2"})
	caSecret := newTestCA(t, ironic, now)
	otherCA := newTestCA(t, ironic, now)
	dnsNames, ips := CertificateSANs(ironic, "")

	valid := NewGeneratedSecret(ironic, GeneratedTLSSecretName(ironic), corev1.SecretTypeTLS)
	_, err := UpdateServerCertificate(valid, caSecret, dnsNames, ips, now)
	require.NoError(t, err)
	signedByOther := NewGeneratedSecret(ironic, GeneratedTLSSecretName(ironic), corev1.SecretTypeTLS)
	_, err = UpdateServerCertificate(signedByOther, otherCA, dnsNames, ips, now)
	require.NoError(t, err)
	leafOnly := parseServerCertificate(t, valid)

	caCert, caKey, err := parseKeyPair(caSecret.Data[caCertKey], caSecret.Data[caKeyKey])
	require.NoError(t, err)
	reversedDNSNames, reversedIPs := slices.Clone(dnsNames), slices.Clone(ips)
	slices.Reverse(reversedDNSNames)
	slices.Reverse(reversedIPs)
	reorderedPEM, reorderedKey, err := generateServerCertificate(caCert, caKey, reversedDNSNames, reversedIPs, now)
	require.NoError(t, err)
	reordered := map[string][]byte{
		corev1.TLSCertKey:       append(reorderedPEM, caSecret.Data[caCertKey]...),
		corev1.TLSPrivateKeyKey: reorderedKey,
		caCertKey:               caSecret.Data[caCertKey],
	}
	otherCACert, _, err := parseKeyPair(signedByOther.Data[corev1.TLSCertKey], signedByOther.Data[corev1.TLSPrivateKeyKey])
	require.NoError(t, err)

	withData := func(changes map[string][]byte) map[string][]byte {
		result := map[string][]byte{}
		for key, value := range valid.Data {
			result[key] = value
		}
		for key, value := range changes {
			result[key] = value
		}
		return result
	}

	testCases := []struct {
		Scenario string
		Data     map[string][]byte
		Now      time.Time
		IPs      []net.IP
		Reason   string
	}{
		{
			Scenario: "valid",
			Data:     valid.Data,
		},
		{
			Scenario: "same addresses in another order",
			Data:     reordered,
		},
		{
			Scenario: "empty",
			Reason:   "CA certificate changed",
		},
		{
			Scenario: "garbage",
			Data:     withData(map[string][]byte{corev1.TLSCertKey: []byte("banana")}),
			Reason:   "invalid certificate",
		},
		{
			Scenario: "key mismatch",
			Data:     withData(map[string][]byte{corev1.TLSPrivateKeyKey: signedByOther.Data[corev1.TLSPrivateKeyKey]}),
			Reason:   "invalid certificate",
		},
		{
			Scenario: "signed by another CA",
			Data:     withData(map[string][]byte{corev1.TLSCertKey: signedByOther.Data[corev1.TLSCertKey], corev1.TLSPrivateKeyKey: signedByOther.Data[corev1.TLSPrivateKeyKey]}),
			Reason:   "unexpected certificate chain",
		},
		{
			Scenario: "signed by another CA with the expected chain",
			Data:     withData(map[string][]byte{corev1.TLSCertKey: append(encodeCertificate(otherCACert.Raw), caSecret.Data[caCertKey]...), corev1.TLSPrivateKeyKey: signedByOther.Data[corev1.TLSPrivateKeyKey]}),
			Reason:   "invalid certificate: x509: certificate signed by unknown authority",
		},
		{
			Scenario: "CA missing from the chain",
			Data:     withData(map[string][]byte{corev1.TLSCertKey: encodeCertificate(leafOnly.Raw)}),
			Reason:   "unexpected certificate chain",
		},
		{
			Scenario: "expires soon",
			Data:     valid.Data,
			Now:      now.Add(certificateValidity - certificateRenewal + time.Hour),
			Reason:   "certificate expires soon",
		},
		{
			Scenario: "expired",
			Data:     valid.Data,
			Now:      now.Add(certificateValidity + time.Hour),
			Reason:   "invalid certificate",
		},
		{
			Scenario: "address changed",
			Data:     valid.Data,
			IPs:      parseIPs("127.0.0.1", "::1", "192.168.0.3"),
			Reason:   "addresses changed",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.Scenario, func(t *testing.T) {
			checkTime := tc.Now
			if checkTime.IsZero() {
				checkTime = now
			}
			expectedIPs := tc.IPs
			if expectedIPs == nil {
				expectedIPs = ips
			}

			secret := NewGeneratedSecret(ironic, GeneratedTLSSecretName(ironic), corev1.SecretTypeTLS)
			for key, value := range tc.Data {
				secret.Data[key] = value
			}

			reason, err := UpdateServerCertificate(secret, caSecret, dnsNames, expectedIPs, checkTime)
			require.NoError(t, err)
			if tc.Reason != "" {
				assert.Contains(t, reason, tc.Reason)
			}
			if tc.Reason == "" {
				assert.Empty(t, reason)
				assert.Equal(t, tc.Data, secret.Data)
			} else {
				assert.Empty(t, checkServerCertificate(secret, caCert, caSecret.Data[caCertKey], dnsNames, expectedIPs, checkTime))
			}
		})
	}
}

func TestIsGeneratedSecret(t *testing.T) {
	ironic := newCertificateTestIronic(metal3api.Networking{})
	owner := metav1.OwnerReference{UID: ironic.UID}

	generated := NewGeneratedSecret(ironic, GeneratedTLSSecretName(ironic), corev1.SecretTypeTLS)
	generated.OwnerReferences = []metav1.OwnerReference{owner}
	assert.True(t, IsGeneratedSecret(generated, ironic))

	notOwned := NewGeneratedSecret(ironic, GeneratedTLSSecretName(ironic), corev1.SecretTypeTLS)
	assert.False(t, IsGeneratedSecret(notOwned, ironic))

	userSecret := &corev1.Secret{ObjectMeta: metav1.ObjectMeta{OwnerReferences: []metav1.OwnerReference{owner}}}
	assert.False(t, IsGeneratedSecret(userSecret, ironic))
}

func TestNextCertificateCheck(t *testing.T) {
	now := time.Now()
	ironic := newCertificateTestIronic(metal3api.Networking{IPAddress: "192.168.0.2"})
	caSecret := newTestCA(t, ironic, now)
	secret := NewGeneratedSecret(ironic, GeneratedTLSSecretName(ironic), corev1.SecretTypeTLS)
	dnsNames, ips := CertificateSANs(ironic, "")
	_, err := UpdateServerCertificate(secret, caSecret, dnsNames, ips, now)
	require.NoError(t, err)
	cert := parseServerCertificate(t, secret)
	caCert, _, err := parseKeyPair(caSecret.Data[caCertKey], caSecret.Data[caKeyKey])
	require.NoError(t, err)

	assert.Equal(t, time.Hour, NextCertificateCheck(secret, caSecret, time.Hour, now))
	leafDue := cert.NotAfter.Add(-certificateRenewal - 5*time.Minute)
	assert.Equal(t, 5*time.Minute, NextCertificateCheck(secret, caSecret, time.Hour, leafDue))
	caDue := caCert.NotAfter.Add(-certificateValidity - 10*time.Minute)
	laterSecret := NewGeneratedSecret(ironic, GeneratedTLSSecretName(ironic), corev1.SecretTypeTLS)
	_, err = UpdateServerCertificate(laterSecret, caSecret, dnsNames, ips, caDue)
	require.NoError(t, err)
	assert.Equal(t, 10*time.Minute, NextCertificateCheck(laterSecret, caSecret, time.Hour, caDue))
	assert.Equal(t, time.Second, NextCertificateCheck(secret, caSecret, time.Hour, cert.NotAfter))
}
