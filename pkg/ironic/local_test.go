package ironic

import (
	"net"
	"slices"
	"testing"

	"github.com/go-logr/logr"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/utils/ptr"

	metal3api "github.com/metal3-io/ironic-standalone-operator/api/v1alpha1"
)

func TestGenerateLocalManifestsWithGeneratedCertificate(t *testing.T) {
	versionInfo, err := NewVersionInfo(metal3api.Images{}, "")
	require.NoError(t, err)
	ironic := &metal3api.Ironic{
		ObjectMeta: metav1.ObjectMeta{Name: "local", Namespace: "default"},
		Spec:       metal3api.IronicSpec{TLS: metal3api.TLS{GenerateCertificate: ptr.To(true)}},
	}
	apiSecret, err := GenerateSecret(&ironic.ObjectMeta, "", true)
	require.NoError(t, err)

	manifests, err := GenerateLocalManifests(ControllerContext{VersionInfo: versionInfo, Logger: logr.Discard()},
		&Resources{Ironic: ironic, APISecret: apiSecret})
	require.NoError(t, err)
	assert.Equal(t, "local-tls", ironic.Spec.TLS.CertificateName)

	var tlsSecret *corev1.Secret
	for _, obj := range manifests {
		if secret, ok := obj.(*corev1.Secret); ok {
			assert.NotContains(t, secret.Data, caKeyKey, secret.Name)
			if secret.Name == "local-tls" {
				tlsSecret = secret
			}
		}
	}
	require.NotNil(t, tlsSecret)
	cert := parseServerCertificate(t, tlsSecret)
	assert.True(t, slices.ContainsFunc(cert.IPAddresses, net.IPv4(127, 0, 0, 1).Equal))
}
