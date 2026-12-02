package ironic

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"net"
	"net/url"
	"slices"
	"strings"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/utils/ptr"

	metal3api "github.com/metal3-io/ironic-standalone-operator/api/v1alpha1"
)

const (
	LabelGeneratedCertificate = "ironic.metal3.io/generated-certificate"

	caValidity          = 10 * 365 * 24 * time.Hour
	certificateValidity = 365 * 24 * time.Hour
	certificateRenewal  = 30 * 24 * time.Hour
	clockSkew           = 5 * time.Minute

	caCertKey = "ca.crt"
	caKeyKey  = "ca.key"
)

func GeneratedTLSSecretName(ironic *metal3api.Ironic) string {
	return ironic.Name + "-tls"
}

func GeneratedCASecretName(ironic *metal3api.Ironic) string {
	return ironic.Name + "-tls-ca"
}

func ShouldGenerateCertificate(tlsConf *metal3api.TLS) bool {
	return tlsConf.CertificateName == "" && ptr.Deref(tlsConf.GenerateCertificate, false)
}

func urlHost(rawURL string) string {
	parsed, err := url.Parse(rawURL)
	if err != nil {
		return ""
	}
	return parsed.Hostname()
}

// CheckCertificateGeneration checks that a generated certificate can cover all Ironic addresses.
func CheckCertificateGeneration(ironic *metal3api.IronicSpec) error {
	if ironic.HighAvailability {
		return errors.New("tls.generateCertificate is not supported with highAvailability, provide tls.certificateName instead")
	}

	networking := &ironic.Networking
	fixedHosts := []string{networking.IPAddress, networking.ExternalIP, urlHost(networking.ExternalCallbackURL)}
	if networking.Ingress != nil {
		fixedHosts = append(fixedHosts, networking.Ingress.Host)
	}
	otherHosts := []string{urlHost(networking.ImageServerExternalURL)}
	if networking.Keepalived != nil {
		for _, vip := range networking.Keepalived.AdditionalVIPs {
			otherHosts = append(otherHosts, vip.IPAddress)
		}
	}

	for _, host := range append(fixedHosts, otherHosts...) {
		if strings.Contains(host, "%") {
			return fmt.Errorf("tls.generateCertificate does not support scoped IPv6 address %s", host)
		}
	}

	if !slices.ContainsFunc(fixedHosts, func(host string) bool { return host != "" }) {
		return errors.New("tls.generateCertificate requires networking.ipAddress, networking.externalIP, networking.ingress.host or networking.externalCallbackURL")
	}

	return nil
}

func addHost(host string, dnsNames *[]string, ips *[]net.IP) {
	if host == "" {
		return
	}
	if ip := net.ParseIP(host); ip != nil {
		*ips = append(*ips, ip)
	} else {
		*dnsNames = append(*dnsNames, strings.TrimSuffix(strings.ToLower(host), "."))
	}
}

func serviceNames(name, namespace, domain string) []string {
	result := []string{fmt.Sprintf("%s.%s.svc", name, namespace)}
	if domain = strings.Trim(domain, "."); domain != "" {
		result = append(result, fmt.Sprintf("%s.%s.svc.%s", name, namespace, domain))
	}
	return result
}

func CertificateSANs(ironic *metal3api.Ironic, domain string) (dnsNames []string, ips []net.IP) {
	dnsNames = append(dnsNames, "localhost")
	dnsNames = append(dnsNames, serviceNames(ironic.Name, ironic.Namespace, domain)...)
	if ironic.IsNetworkingServiceEnabled() {
		dnsNames = append(dnsNames, serviceNames(NetworkingServiceName(ironic), ironic.Namespace, domain)...)
	}

	ips = append(ips, net.IPv4(127, 0, 0, 1), net.IPv6loopback)

	networking := &ironic.Spec.Networking
	addHost(networking.IPAddress, &dnsNames, &ips)
	addHost(networking.ExternalIP, &dnsNames, &ips)
	if networking.Ingress != nil {
		addHost(networking.Ingress.Host, &dnsNames, &ips)
	}
	addHost(urlHost(networking.ExternalCallbackURL), &dnsNames, &ips)
	addHost(urlHost(networking.ImageServerExternalURL), &dnsNames, &ips)
	if networking.Keepalived != nil && networking.Keepalived.Enabled {
		for _, vip := range networking.Keepalived.AdditionalVIPs {
			addHost(vip.IPAddress, &dnsNames, &ips)
		}
	}

	return normalizeDNSNames(dnsNames), normalizeIPs(ips)
}

func normalizeDNSNames(dnsNames []string) []string {
	result := slices.Clone(dnsNames)
	slices.Sort(result)
	return slices.Compact(result)
}

func normalizeIPs(ips []net.IP) []net.IP {
	result := make([]net.IP, 0, len(ips))
	for _, ip := range ips {
		if ip4 := ip.To4(); ip4 != nil {
			ip = ip4
		}
		result = append(result, ip)
	}
	slices.SortFunc(result, func(a, b net.IP) int { return bytes.Compare(a, b) })
	return slices.CompactFunc(result, net.IP.Equal)
}

func NewGeneratedSecret(ironic *metal3api.Ironic, name string, secretType corev1.SecretType) *corev1.Secret {
	return &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{
			Name:      name,
			Namespace: ironic.Namespace,
			Labels: map[string]string{
				metal3api.LabelEnvironmentName: metal3api.LabelEnvironmentValue,
				LabelGeneratedCertificate:      "true",
			},
		},
		Type: secretType,
		Data: map[string][]byte{},
	}
}

func IsGeneratedSecret(secret *corev1.Secret, ironic *metal3api.Ironic) bool {
	if secret.Labels[LabelGeneratedCertificate] != "true" {
		return false
	}
	return slices.ContainsFunc(secret.OwnerReferences, func(ref metav1.OwnerReference) bool {
		return ref.UID == ironic.UID
	})
}

func newSerialNumber() (*big.Int, error) {
	return rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
}

func encodeCertificate(der []byte) []byte {
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
}

func newKey() (*ecdsa.PrivateKey, []byte, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, nil, fmt.Errorf("cannot generate a private key: %w", err)
	}
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return nil, nil, fmt.Errorf("cannot encode a private key: %w", err)
	}
	return key, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}), nil
}

func generateCA(ironic *metal3api.Ironic, now time.Time) (certPEM, keyPEM []byte, err error) {
	key, keyPEM, err := newKey()
	if err != nil {
		return nil, nil, err
	}
	serial, err := newSerialNumber()
	if err != nil {
		return nil, nil, err
	}

	template := &x509.Certificate{
		SerialNumber:          serial,
		Subject:               pkix.Name{CommonName: fmt.Sprintf("%s.%s Ironic CA", ironic.Name, ironic.Namespace)},
		NotBefore:             now.Add(-clockSkew),
		NotAfter:              now.Add(caValidity),
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
		BasicConstraintsValid: true,
		IsCA:                  true,
		MaxPathLenZero:        true,
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		return nil, nil, fmt.Errorf("cannot create a CA certificate: %w", err)
	}

	return encodeCertificate(der), keyPEM, nil
}

func generateServerCertificate(caCert *x509.Certificate, caKey any, dnsNames []string, ips []net.IP, now time.Time) (certPEM, keyPEM []byte, err error) {
	key, keyPEM, err := newKey()
	if err != nil {
		return nil, nil, err
	}
	serial, err := newSerialNumber()
	if err != nil {
		return nil, nil, err
	}

	notAfter := now.Add(certificateValidity)
	if caCert.NotAfter.Before(notAfter) {
		notAfter = caCert.NotAfter
	}

	template := &x509.Certificate{
		SerialNumber: serial,
		Subject:      pkix.Name{CommonName: dnsNames[0]},
		NotBefore:    now.Add(-clockSkew),
		NotAfter:     notAfter,
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		DNSNames:     dnsNames,
		IPAddresses:  ips,
	}
	der, err := x509.CreateCertificate(rand.Reader, template, caCert, &key.PublicKey, caKey)
	if err != nil {
		return nil, nil, fmt.Errorf("cannot create a server certificate: %w", err)
	}

	return encodeCertificate(der), keyPEM, nil
}

func parseKeyPair(certPEM, keyPEM []byte) (*x509.Certificate, any, error) {
	pair, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		return nil, nil, err
	}
	cert, err := x509.ParseCertificate(pair.Certificate[0])
	if err != nil {
		return nil, nil, err
	}
	return cert, pair.PrivateKey, nil
}

func checkCA(secret *corev1.Secret, now time.Time) string {
	cert, _, err := parseKeyPair(secret.Data[caCertKey], secret.Data[caKeyKey])
	switch {
	case err != nil:
		return fmt.Sprintf("invalid CA: %v", err)
	case !cert.BasicConstraintsValid || !cert.IsCA || cert.KeyUsage&x509.KeyUsageCertSign == 0:
		return "invalid CA: not a CA certificate"
	case now.Before(cert.NotBefore):
		return "invalid CA: not valid yet"
	case cert.NotAfter.Sub(now) < certificateValidity:
		return "CA expires soon"
	}
	return ""
}

// UpdateCASecret replaces an invalid or expiring CA and returns the reason.
func UpdateCASecret(secret *corev1.Secret, ironic *metal3api.Ironic, now time.Time) (string, error) {
	reason := checkCA(secret, now)
	if reason == "" {
		return "", nil
	}

	certPEM, keyPEM, err := generateCA(ironic, now)
	if err != nil {
		return "", err
	}
	secret.Data = map[string][]byte{caCertKey: certPEM, caKeyKey: keyPEM}
	return reason, nil
}

func checkServerCertificate(secret *corev1.Secret, caCert *x509.Certificate, caPEM []byte, dnsNames []string, ips []net.IP, now time.Time) string {
	if !bytes.Equal(secret.Data[caCertKey], caPEM) {
		return "CA certificate changed"
	}

	cert, _, err := parseKeyPair(secret.Data[corev1.TLSCertKey], secret.Data[corev1.TLSPrivateKeyKey])
	if err != nil {
		return fmt.Sprintf("invalid certificate: %v", err)
	}
	if !bytes.Equal(secret.Data[corev1.TLSCertKey], append(encodeCertificate(cert.Raw), caPEM...)) {
		return "unexpected certificate chain"
	}

	roots := x509.NewCertPool()
	roots.AddCert(caCert)
	_, err = cert.Verify(x509.VerifyOptions{
		Roots:       roots,
		CurrentTime: now,
		KeyUsages:   []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	})
	if err != nil {
		return fmt.Sprintf("invalid certificate: %v", err)
	}

	if cert.NotAfter.Sub(now) < certificateRenewal {
		return "certificate expires soon"
	}
	if !slices.Equal(normalizeDNSNames(cert.DNSNames), dnsNames) || !slices.EqualFunc(normalizeIPs(cert.IPAddresses), ips, net.IP.Equal) {
		return "addresses changed"
	}
	return ""
}

// UpdateServerCertificate reissues an invalid or outdated certificate and returns the reason.
func UpdateServerCertificate(secret, caSecret *corev1.Secret, dnsNames []string, ips []net.IP, now time.Time) (string, error) {
	caPEM := caSecret.Data[caCertKey]
	caCert, caKey, err := parseKeyPair(caPEM, caSecret.Data[caKeyKey])
	if err != nil {
		return "", fmt.Errorf("invalid CA in secret %s/%s: %w", caSecret.Namespace, caSecret.Name, err)
	}

	reason := checkServerCertificate(secret, caCert, caPEM, dnsNames, ips, now)
	if reason == "" {
		return "", nil
	}

	certPEM, keyPEM, err := generateServerCertificate(caCert, caKey, dnsNames, ips, now)
	if err != nil {
		return "", err
	}
	secret.Data = map[string][]byte{
		corev1.TLSCertKey:       append(certPEM, caPEM...),
		corev1.TLSPrivateKeyKey: keyPEM,
		caCertKey:               caPEM,
	}
	return reason, nil
}

func NextCertificateCheck(secret, caSecret *corev1.Secret, maxWait time.Duration, now time.Time) time.Duration {
	result := maxWait
	if cert, _, err := parseKeyPair(secret.Data[corev1.TLSCertKey], secret.Data[corev1.TLSPrivateKeyKey]); err == nil {
		result = min(result, cert.NotAfter.Add(-certificateRenewal).Sub(now))
	}
	if caCert, _, err := parseKeyPair(caSecret.Data[caCertKey], caSecret.Data[caKeyKey]); err == nil {
		result = min(result, caCert.NotAfter.Add(-certificateValidity).Sub(now))
	}
	// RequeueAfter of zero disables the requeue.
	return max(result, time.Second)
}

// GenerateLocalCertificate generates a TLS secret for local mode without keeping the CA key.
func GenerateLocalCertificate(ironic *metal3api.Ironic, now time.Time) (*corev1.Secret, error) {
	caSecret := NewGeneratedSecret(ironic, GeneratedCASecretName(ironic), corev1.SecretTypeOpaque)
	if _, err := UpdateCASecret(caSecret, ironic, now); err != nil {
		return nil, err
	}

	secret := NewGeneratedSecret(ironic, GeneratedTLSSecretName(ironic), corev1.SecretTypeTLS)
	dnsNames, ips := CertificateSANs(ironic, "")
	if _, err := UpdateServerCertificate(secret, caSecret, dnsNames, ips, now); err != nil {
		return nil, err
	}
	return secret, nil
}
