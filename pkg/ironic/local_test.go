package ironic

import (
	"net"
	"slices"
	"strings"
	"testing"

	"github.com/go-logr/logr/funcr"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/utils/ptr"

	metal3api "github.com/metal3-io/ironic-standalone-operator/api/v1alpha1"
)

func newLocalTestResources(t *testing.T, tlsConf metal3api.TLS, logs *[]string) (ControllerContext, *Resources) {
	t.Helper()

	versionInfo, err := NewVersionInfo(metal3api.Images{}, "")
	require.NoError(t, err)
	logger := funcr.New(func(_, args string) { *logs = append(*logs, args) }, funcr.Options{})
	cctx := ControllerContext{VersionInfo: versionInfo, Logger: logger}

	ironic := &metal3api.Ironic{
		ObjectMeta: metav1.ObjectMeta{Name: "local", Namespace: "default"},
		Spec:       metal3api.IronicSpec{TLS: tlsConf},
	}
	apiSecret, err := GenerateSecret(&ironic.ObjectMeta, "", true)
	require.NoError(t, err)

	return cctx, &Resources{Ironic: ironic, APISecret: apiSecret}
}

func findSecret(manifests []runtime.Object, name string) *corev1.Secret {
	for _, obj := range manifests {
		if secret, ok := obj.(*corev1.Secret); ok && secret.Name == name {
			return secret
		}
	}
	return nil
}

func TestGenerateLocalManifestsWithGeneratedCertificate(t *testing.T) {
	var logs []string
	cctx, resources := newLocalTestResources(t, metal3api.TLS{GenerateCertificate: ptr.To(true)}, &logs)

	manifests, err := GenerateLocalManifests(cctx, resources)
	require.NoError(t, err)

	assert.Equal(t, "local-tls", resources.Ironic.Spec.TLS.CertificateName)
	secret := findSecret(manifests, "local-tls")
	require.NotNil(t, secret)
	assert.Equal(t, corev1.SecretTypeTLS, secret.Type)
	assert.NotContains(t, secret.Data, caKeyKey)
	assert.Nil(t, findSecret(manifests, "local-tls-ca"))

	cert := parseServerCertificate(t, secret)
	assert.True(t, slices.ContainsFunc(cert.IPAddresses, net.IPv4(127, 0, 0, 1).Equal))
	assert.Contains(t, cert.DNSNames, "localhost")
	assert.NotContains(t, strings.Join(logs, "\n"), "WARNING")
}

func TestGenerateLocalManifestsWithoutGeneratedCertificate(t *testing.T) {
	for _, generate := range []*bool{nil, ptr.To(false)} {
		var logs []string
		cctx, resources := newLocalTestResources(t, metal3api.TLS{GenerateCertificate: generate}, &logs)

		_, err := GenerateLocalManifests(cctx, resources)
		require.NoError(t, err)
		assert.Empty(t, resources.Ironic.Spec.TLS.CertificateName)
		assert.Nil(t, resources.TLSSecret)
		assert.Equal(t, generate == nil, strings.Contains(strings.Join(logs, "\n"), "WARNING: TLS will be enabled by default"))
	}
}

func TestGenerateLocalManifestsRejectsGeneratedCA(t *testing.T) {
	var logs []string
	cctx, resources := newLocalTestResources(t, metal3api.TLS{
		GenerateCertificate: ptr.To(false),
		TrustedCA: &metal3api.ResourceReferenceWithKey{
			ResourceReference: metal3api.ResourceReference{Name: "other-tls-ca", Kind: metal3api.ResourceKindSecret},
			Key:               "ca.crt",
		},
	}, &logs)
	resources.TrustedCASecret = &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{Name: "other-tls-ca", Namespace: "default", Labels: map[string]string{LabelGeneratedCertificate: "true"}},
		Data:       map[string][]byte{caCertKey: []byte("cert"), caKeyKey: []byte("key")},
	}

	_, err := GenerateLocalManifests(cctx, resources)
	require.ErrorContains(t, err, "secret other-tls-ca contains the private key of a generated CA")
}
