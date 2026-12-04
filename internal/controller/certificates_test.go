package controller

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/tools/events"
	"k8s.io/utils/ptr"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"

	metal3api "github.com/metal3-io/ironic-standalone-operator/api/v1alpha1"
	"github.com/metal3-io/ironic-standalone-operator/pkg/ironic"
)

const (
	testTLSSecretName = "test-ironic-tls"
	testCASecretName  = "test-ironic-tls-ca"
)

func newGeneratingIronic() *metal3api.Ironic {
	ironicObj := newTestIronic()
	ironicObj.Spec.Networking.IPAddress = "192.168.0.2"
	ironicObj.Spec.TLS.GenerateCertificate = ptr.To(true)
	return ironicObj
}

func getTestSecret(t *testing.T, cl client.Client, name string) *corev1.Secret {
	t.Helper()
	secret := &corev1.Secret{}
	require.NoError(t, cl.Get(t.Context(), types.NamespacedName{Namespace: "test-ns", Name: name}, secret))
	return secret
}

func newTestUserSecret(name string) *corev1.Secret {
	return &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "test-ns", Labels: environmentLabels()},
		Data:       map[string][]byte{"tls.crt": []byte("user"), "tls.key": []byte("user")},
	}
}

func hasEvent(evts []string, prefix string) bool {
	return slices.ContainsFunc(evts, func(evt string) bool { return strings.HasPrefix(evt, prefix) })
}

func TestEnsureTLSSecret_Lifecycle(t *testing.T) {
	scheme := newTestScheme()
	recorder := events.NewFakeRecorder(10)
	ironicObj := newGeneratingIronic()

	failUpdate := true
	builder := fake.NewClientBuilder().WithScheme(scheme).WithStatusSubresource(ironicObj).WithObjects(ironicObj).WithInterceptorFuncs(interceptor.Funcs{
		Update: func(ctx context.Context, cl client.WithWatch, obj client.Object, opts ...client.UpdateOption) error {
			if _, ok := obj.(*metal3api.Ironic); ok && failUpdate {
				failUpdate = false
				return errors.New("conflict")
			}
			return cl.Update(ctx, obj, opts...)
		},
	})
	r := newTestReconciler(scheme, builder, recorder)
	cctx := newTestControllerContext(t, scheme, r.Client)

	// The first spec update fails; the retry must reuse both secrets.
	_, _, err := r.ensureTLSSecret(cctx, ironicObj)
	require.ErrorContains(t, err, "conflict")
	first := getTestSecret(t, r.Client, testTLSSecretName)
	ironicObj.Spec.TLS.CertificateName = ""
	_, requeue, err := r.ensureTLSSecret(cctx, ironicObj)
	require.NoError(t, err)
	assert.True(t, requeue)

	updated := &metal3api.Ironic{}
	require.NoError(t, r.Get(t.Context(), client.ObjectKeyFromObject(ironicObj), updated))
	assert.Equal(t, testTLSSecretName, updated.Spec.TLS.CertificateName)
	secrets := &corev1.SecretList{}
	require.NoError(t, r.List(t.Context(), secrets))
	assert.Len(t, secrets.Items, 2)
	for _, name := range []string{testTLSSecretName, testCASecretName} {
		assert.True(t, ironic.IsGeneratedSecret(getTestSecret(t, r.Client, name), ironicObj), name)
	}
	tlsSecret := getTestSecret(t, r.Client, testTLSSecretName)
	assert.Equal(t, first.Data, tlsSecret.Data)
	assert.Equal(t, corev1.SecretTypeTLS, tlsSecret.Type)
	assert.NotContains(t, tlsSecret.Data, "ca.key")
	drainEvents(recorder)

	_, requeue, err = r.ensureTLSSecret(cctx, updated)
	require.NoError(t, err)
	assert.False(t, requeue)
	assert.Equal(t, tlsSecret.ResourceVersion, getTestSecret(t, r.Client, testTLSSecretName).ResourceVersion)
	assert.Empty(t, drainEvents(recorder))
	assert.Equal(t, time.Hour, certificateCheckResult(updated).RequeueAfter)

	ca := getTestSecret(t, r.Client, testCASecretName)
	updated.Spec.Networking.IPAddress = "192.168.0.3"
	_, _, err = r.ensureTLSSecret(cctx, updated)
	require.NoError(t, err)
	renewed := getTestSecret(t, r.Client, testTLSSecretName)
	assert.NotEqual(t, tlsSecret.Data["tls.crt"], renewed.Data["tls.crt"])
	assert.Equal(t, ca.Data, getTestSecret(t, r.Client, testCASecretName).Data)
	assert.True(t, hasEvent(drainEvents(recorder), "Normal CertificateRenewed"))

	updated.Spec.HighAvailability = true
	_, _, err = r.ensureTLSSecret(cctx, updated)
	require.ErrorContains(t, err, "not supported with highAvailability")
	assert.True(t, hasEvent(drainEvents(recorder), "Warning CertificateError"))

	// false ends management, the certificate is used as it is.
	updated.Spec.TLS.GenerateCertificate = ptr.To(false)
	tlsSecret, _, err = r.ensureTLSSecret(cctx, updated)
	require.NoError(t, err)
	assert.Equal(t, renewed.Data, tlsSecret.Data)
	assert.Empty(t, drainEvents(recorder))
	assert.Zero(t, certificateCheckResult(updated).RequeueAfter)
}

func TestEnsureTLSSecret_RecreatesDeletedSecrets(t *testing.T) {
	testCases := []struct {
		Scenario      string
		Deleted       []string
		Generate      bool
		ExpectedError string
		NewCA         bool
	}{
		{Scenario: "server certificate", Deleted: []string{testTLSSecretName}, Generate: true},
		{Scenario: "CA", Deleted: []string{testCASecretName}, Generate: true, NewCA: true},
		{Scenario: "both", Deleted: []string{testTLSSecretName, testCASecretName}, Generate: true, NewCA: true},
		{Scenario: "both without generation", Deleted: []string{testTLSSecretName, testCASecretName}, ExpectedError: "cannot load secret test-ns/test-ironic-tls"},
	}

	for _, tc := range testCases {
		t.Run(tc.Scenario, func(t *testing.T) {
			scheme := newTestScheme()
			ironicObj := newGeneratingIronic()
			recorder := events.NewFakeRecorder(10)
			r := newTestReconciler(scheme, fake.NewClientBuilder().WithScheme(scheme).WithStatusSubresource(ironicObj).WithObjects(ironicObj), recorder)
			cctx := newTestControllerContext(t, scheme, r.Client)
			_, _, err := r.ensureTLSSecret(cctx, ironicObj)
			require.NoError(t, err)
			oldCA := getTestSecret(t, r.Client, testCASecretName).Data["ca.crt"]
			for _, name := range tc.Deleted {
				require.NoError(t, r.Delete(t.Context(), getTestSecret(t, r.Client, name)))
			}
			drainEvents(recorder)

			ironicObj.Spec.TLS.GenerateCertificate = ptr.To(tc.Generate)
			tlsSecret, _, err := r.ensureTLSSecret(cctx, ironicObj)
			if tc.ExpectedError != "" {
				require.ErrorContains(t, err, tc.ExpectedError)
				return
			}
			require.NoError(t, err)
			newCA := getTestSecret(t, r.Client, testCASecretName).Data["ca.crt"]
			assert.Equal(t, newCA, tlsSecret.Data["ca.crt"])
			assert.Equal(t, tc.NewCA, !slices.Equal(oldCA, newCA))
			assert.Equal(t, tc.NewCA, hasEvent(drainEvents(recorder), "Warning CAReplaced"))
		})
	}
}

func TestEnsureTLSSecret_RefusesForeignSecrets(t *testing.T) {
	testCases := []struct {
		Scenario        string
		Name            string
		CertificateName string
		Labels          map[string]string
		Owners          []metav1.OwnerReference
	}{
		{Scenario: "user secret with the generated name", Name: testTLSSecretName, Labels: environmentLabels()},
		{
			Scenario:        "generated label with a wrong owner",
			Name:            testCASecretName,
			CertificateName: testTLSSecretName,
			Labels:          map[string]string{metal3api.LabelEnvironmentName: metal3api.LabelEnvironmentValue, ironic.LabelGeneratedCertificate: "true"},
			Owners:          []metav1.OwnerReference{{APIVersion: "v1", Kind: "ConfigMap", Name: "other", UID: "other-uid"}},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.Scenario, func(t *testing.T) {
			scheme := newTestScheme()
			recorder := events.NewFakeRecorder(10)
			ironicObj := newGeneratingIronic()
			ironicObj.Spec.TLS.CertificateName = tc.CertificateName
			foreign := newTestUserSecret(tc.Name)
			foreign.Labels = tc.Labels
			foreign.OwnerReferences = tc.Owners

			r := newTestReconciler(scheme, fake.NewClientBuilder().WithScheme(scheme).WithStatusSubresource(ironicObj).WithObjects(ironicObj, foreign), recorder)
			cctx := newTestControllerContext(t, scheme, r.Client)

			_, _, err := r.ensureTLSSecret(cctx, ironicObj)
			require.ErrorContains(t, err, "secret test-ns/"+tc.Name+" already exists and was not generated for this Ironic")
			after := getTestSecret(t, r.Client, tc.Name)
			assert.Equal(t, foreign.Data, after.Data)
			assert.Equal(t, tc.Owners, after.OwnerReferences)
			assert.True(t, hasEvent(drainEvents(recorder), "Warning InvalidLinkedResource"))
		})
	}
}

func TestEnsureTLSSecret_UserSecretReplacesGenerated(t *testing.T) {
	scheme := newTestScheme()
	ironicObj := newGeneratingIronic()
	r := newTestReconciler(scheme, fake.NewClientBuilder().WithScheme(scheme).WithObjects(ironicObj), events.NewFakeRecorder(10))
	cctx := newTestControllerContext(t, scheme, r.Client)
	_, _, err := r.ensureTLSSecret(cctx, ironicObj)
	require.NoError(t, err)

	require.NoError(t, r.Delete(t.Context(), getTestSecret(t, r.Client, testTLSSecretName)))
	userSecret := newTestUserSecret(testTLSSecretName)
	require.NoError(t, r.Create(t.Context(), userSecret))
	// A user certificate is not checked against generation limits.
	ironicObj.Spec.HighAvailability = true
	ironicObj.Spec.Networking.IPAddress = ""

	tlsSecret, requeue, err := r.ensureTLSSecret(cctx, ironicObj)
	require.NoError(t, err)
	assert.False(t, requeue)
	assert.Equal(t, userSecret.Data, tlsSecret.Data)
}

func TestEnsureTLSSecret_NoGeneration(t *testing.T) {
	for _, generate := range []*bool{nil, ptr.To(false)} {
		scheme := newTestScheme()
		ironicObj := newTestIronic()
		ironicObj.Spec.TLS.GenerateCertificate = generate

		r := newTestReconciler(scheme, fake.NewClientBuilder().WithScheme(scheme).WithObjects(ironicObj), events.NewFakeRecorder(10))
		cctx := newTestControllerContext(t, scheme, r.Client)

		tlsSecret, requeue, err := r.ensureTLSSecret(cctx, ironicObj)
		require.NoError(t, err)
		assert.False(t, requeue)
		assert.Nil(t, tlsSecret)
	}
}

func TestMountedSecrets_RejectGeneratedCA(t *testing.T) {
	scheme := newTestScheme()
	ironicObj := newGeneratingIronic()
	r := newTestReconciler(scheme, fake.NewClientBuilder().WithScheme(scheme).WithObjects(ironicObj), events.NewFakeRecorder(10))
	cctx := newTestControllerContext(t, scheme, r.Client)
	_, _, err := r.ensureTLSSecret(cctx, ironicObj)
	require.NoError(t, err)
	caSecret := getTestSecret(t, r.Client, testCASecretName)
	caErr := "secret test-ironic-tls-ca contains the private key of a generated CA, use ca.crt from secret test-ironic-tls instead"

	// A missing database secret is not an error here.
	ironicObj.Spec.Database = &metal3api.Database{CredentialsName: "missing"}
	secrets, err := r.mountedSecrets(cctx, ironicObj, ironic.Resources{})
	require.NoError(t, err)
	require.NoError(t, ironic.CheckGeneratedCAUse(secrets...))

	ironicObj.Spec.Database.TLSCertificateName = testCASecretName
	secrets, err = r.mountedSecrets(cctx, ironicObj, ironic.Resources{})
	require.NoError(t, err)
	require.EqualError(t, ironic.CheckGeneratedCAUse(secrets...), caErr)

	ironicObj.Spec.Database = nil
	secrets, err = r.mountedSecrets(cctx, ironicObj, ironic.Resources{SwitchConfigSecret: caSecret})
	require.NoError(t, err)
	require.EqualError(t, ironic.CheckGeneratedCAUse(secrets...), caErr)
}
