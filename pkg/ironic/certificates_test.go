package ironic

import (
	"bytes"
	"crypto/x509"
	"encoding/pem"
	"maps"
	"net"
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

func newTestCA(t *testing.T, ironic *metal3api.Ironic, now time.Time) *corev1.Secret {
	t.Helper()
	caSecret := NewGeneratedSecret(ironic, GeneratedCASecretName(ironic), corev1.SecretTypeOpaque)
	_, err := UpdateCASecret(caSecret, ironic, now)
	require.NoError(t, err)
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

func TestCertificateSANs(t *testing.T) {
	testCases := []struct {
		Scenario   string
		Networking metal3api.Networking
		Domain     string
		Service    bool
		DNSNames   []string
		IPs        []string
	}{
		{
			Scenario: "defaults",
			DNSNames: []string{"localhost", "test.test-ns.svc"},
			IPs:      []string{"127.0.0.1", "::1"},
		},
		{
			Scenario: "IPv6 with external IP and keepalived",
			Networking: metal3api.Networking{
				IPAddress:  "FD00::2",
				ExternalIP: "2001:db8::1",
				Keepalived: &metal3api.KeepalivedConfig{
					Enabled:        true,
					AdditionalVIPs: []metal3api.KeepalivedIP{{IPAddress: "fd00::2", Interface: "eth1"}},
				},
			},
			DNSNames: []string{"localhost", "test.test-ns.svc"},
			IPs:      []string{"127.0.0.1", "::1", "2001:db8::1", "fd00::2"},
		},
		{
			Scenario: "URL hosts",
			Networking: metal3api.Networking{
				Ingress:                &metal3api.Ingress{Host: "Ironic.Example.com"},
				ExternalCallbackURL:    "https://[2001:db8::5]:6385",
				ImageServerExternalURL: "https://ironic.example.com.:6183/path",
			},
			DNSNames: []string{"ironic.example.com", "localhost", "test.test-ns.svc"},
			IPs:      []string{"127.0.0.1", "::1", "2001:db8::5"},
		},
		{
			Scenario:   "networking service with domain",
			Networking: metal3api.Networking{IPAddress: "192.168.0.2"},
			Domain:     "cluster.local",
			Service:    true,
			DNSNames: []string{
				"localhost",
				"test-networking-service.test-ns.svc", "test-networking-service.test-ns.svc.cluster.local",
				"test.test-ns.svc", "test.test-ns.svc.cluster.local",
			},
			IPs: []string{"127.0.0.1", "192.168.0.2", "::1"},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.Scenario, func(t *testing.T) {
			ironic := newCertificateTestIronic(tc.Networking)
			if tc.Service {
				ironic.Spec.NetworkingService = &metal3api.NetworkingService{Enabled: true}
			}

			dnsNames, ips := CertificateSANs(ironic, tc.Domain)
			assert.Equal(t, tc.DNSNames, dnsNames)
			assert.Equal(t, parseIPs(tc.IPs...), ips)
		})
	}
}

func TestGenerateCertificates(t *testing.T) {
	now := time.Now()
	ironic := newCertificateTestIronic(metal3api.Networking{IPAddress: "fd00::2"})
	caSecret := newTestCA(t, ironic, now)

	secret := NewGeneratedSecret(ironic, GeneratedTLSSecretName(ironic), corev1.SecretTypeTLS)
	dnsNames, ips := CertificateSANs(ironic, "cluster.local")
	_, err := UpdateServerCertificate(secret, caSecret, dnsNames, ips, now)
	require.NoError(t, err)

	assert.NotContains(t, secret.Data, caKeyKey)
	assert.Equal(t, caSecret.Data[caCertKey], secret.Data[caCertKey])
	assert.True(t, bytes.HasSuffix(secret.Data[corev1.TLSCertKey], caSecret.Data[caCertKey]))

	cert := parseServerCertificate(t, secret)
	assert.Equal(t, []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}, cert.ExtKeyUsage)

	// BMO trusts tls.crt, so a new certificate must verify against a pool built from the old one.
	roots := x509.NewCertPool()
	require.True(t, roots.AppendCertsFromPEM(secret.Data[corev1.TLSCertKey]))
	renewed := NewGeneratedSecret(ironic, GeneratedTLSSecretName(ironic), corev1.SecretTypeTLS)
	_, err = UpdateServerCertificate(renewed, caSecret, dnsNames, ips, now)
	require.NoError(t, err)
	for _, host := range []string{"test.test-ns.svc.cluster.local", "fd00::2"} {
		_, err = parseServerCertificate(t, renewed).Verify(x509.VerifyOptions{Roots: roots, DNSName: host})
		require.NoError(t, err, host)
	}
	_, err = parseServerCertificate(t, renewed).Verify(x509.VerifyOptions{Roots: roots, DNSName: "other.test-ns.svc"})
	require.Error(t, err)
}

func TestUpdateCASecret(t *testing.T) {
	now := time.Now()
	ironic := newCertificateTestIronic(metal3api.Networking{})
	secret := newTestCA(t, ironic, now)
	valid := maps.Clone(secret.Data)

	reason, err := UpdateCASecret(secret, ironic, now)
	require.NoError(t, err)
	assert.Empty(t, reason)
	assert.Equal(t, valid, secret.Data)

	reason, err = UpdateCASecret(secret, ironic, now.Add(caValidity-certificateValidity+time.Hour))
	require.NoError(t, err)
	assert.Contains(t, reason, "CA expires soon")
	assert.NotEqual(t, valid[caCertKey], secret.Data[caCertKey])
}

func TestUpdateServerCertificate(t *testing.T) {
	now := time.Now()
	ironic := newCertificateTestIronic(metal3api.Networking{IPAddress: "192.168.0.2"})
	caSecret := newTestCA(t, ironic, now)
	dnsNames, ips := CertificateSANs(ironic, "")
	caCert, _, err := parseKeyPair(caSecret.Data[caCertKey], caSecret.Data[caKeyKey])
	require.NoError(t, err)

	valid := NewGeneratedSecret(ironic, GeneratedTLSSecretName(ironic), corev1.SecretTypeTLS)
	_, err = UpdateServerCertificate(valid, caSecret, dnsNames, ips, now)
	require.NoError(t, err)
	// Same chain layout, but the certificate is signed by another CA.
	forged := NewGeneratedSecret(ironic, GeneratedTLSSecretName(ironic), corev1.SecretTypeTLS)
	_, err = UpdateServerCertificate(forged, newTestCA(t, ironic, now), dnsNames, ips, now)
	require.NoError(t, err)
	forgedCert := parseServerCertificate(t, forged)

	withData := func(key string, value []byte) map[string][]byte {
		result := maps.Clone(valid.Data)
		result[key] = value
		return result
	}
	forgedData := withData(corev1.TLSCertKey, append(encodeCertificate(forgedCert.Raw), caSecret.Data[caCertKey]...))
	forgedData[corev1.TLSPrivateKeyKey] = forged.Data[corev1.TLSPrivateKeyKey]

	testCases := []struct {
		Scenario string
		Data     map[string][]byte
		Now      time.Time
		IPs      []net.IP
		Reason   string
	}{
		{Scenario: "valid", Data: valid.Data},
		{Scenario: "garbage", Data: withData(corev1.TLSCertKey, []byte("banana")), Reason: "invalid certificate"},
		{Scenario: "signed by another CA", Data: forgedData, Reason: "certificate signed by unknown authority"},
		{
			Scenario: "expires soon",
			Data:     valid.Data,
			Now:      now.Add(certificateValidity - certificateRenewal + time.Hour),
			Reason:   "certificate expires soon",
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
			maps.Copy(secret.Data, tc.Data)

			reason, err := UpdateServerCertificate(secret, caSecret, dnsNames, expectedIPs, checkTime)
			require.NoError(t, err)
			if tc.Reason == "" {
				assert.Empty(t, reason)
				assert.Equal(t, tc.Data, secret.Data)
			} else {
				assert.Contains(t, reason, tc.Reason)
				assert.Empty(t, checkServerCertificate(secret, caCert, caSecret.Data[caCertKey], dnsNames, expectedIPs, checkTime))
			}
		})
	}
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
