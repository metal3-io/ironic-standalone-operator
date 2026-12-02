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

const testTLSSecretName = "test-ironic-tls"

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

func generateTestCertificate(t *testing.T, r *IronicReconciler, ironicObj *metal3api.Ironic) {
	t.Helper()
	cctx := newTestControllerContext(t, r.Scheme, r.Client)
	_, requeue, err := r.ensureTLSSecret(cctx, ironicObj)
	require.NoError(t, err)
	require.True(t, requeue)
}

func TestEnsureTLSSecret_Generates(t *testing.T) {
	scheme := newTestScheme()
	recorder := events.NewFakeRecorder(10)
	ironicObj := newGeneratingIronic()

	r := newTestReconciler(scheme, fake.NewClientBuilder().WithScheme(scheme).WithObjects(ironicObj), recorder)
	cctx := newTestControllerContext(t, scheme, r.Client)

	tlsSecret, requeue, err := r.ensureTLSSecret(cctx, ironicObj)
	require.NoError(t, err)
	assert.True(t, requeue)
	assert.Equal(t, testTLSSecretName, tlsSecret.Name)

	updated := &metal3api.Ironic{}
	require.NoError(t, r.Get(t.Context(), client.ObjectKeyFromObject(ironicObj), updated))
	assert.Equal(t, testTLSSecretName, updated.Spec.TLS.CertificateName)

	for _, name := range []string{testTLSSecretName, "test-ironic-tls-ca"} {
		secret := getTestSecret(t, r.Client, name)
		assert.Equal(t, metal3api.LabelEnvironmentValue, secret.Labels[metal3api.LabelEnvironmentName])
		assert.True(t, ironic.IsGeneratedSecret(secret, ironicObj), name)
	}
	assert.Equal(t, corev1.SecretTypeTLS, getTestSecret(t, r.Client, testTLSSecretName).Type)
	assert.NotContains(t, getTestSecret(t, r.Client, testTLSSecretName).Data, "ca.key")

	evts := drainEvents(recorder)
	require.Len(t, evts, 2)
	assert.Contains(t, evts[0], "CertificateGenerated")
	assert.Contains(t, evts[1], "CertificateGenerated")

	before := getTestSecret(t, r.Client, testTLSSecretName)
	tlsSecret, requeue, err = r.ensureTLSSecret(cctx, updated)
	require.NoError(t, err)
	assert.False(t, requeue)
	assert.Equal(t, before.Data, tlsSecret.Data)
	assert.Equal(t, before.ResourceVersion, getTestSecret(t, r.Client, testTLSSecretName).ResourceVersion)
	assert.Empty(t, drainEvents(recorder))
}

func TestEnsureTLSSecret_RetryAfterFailedUpdate(t *testing.T) {
	scheme := newTestScheme()
	ironicObj := newGeneratingIronic()

	failUpdate := true
	builder := fake.NewClientBuilder().WithScheme(scheme).WithObjects(ironicObj).WithInterceptorFuncs(interceptor.Funcs{
		Update: func(ctx context.Context, cl client.WithWatch, obj client.Object, opts ...client.UpdateOption) error {
			if _, ok := obj.(*metal3api.Ironic); ok && failUpdate {
				failUpdate = false
				return errors.New("conflict")
			}
			return cl.Update(ctx, obj, opts...)
		},
	})
	r := newTestReconciler(scheme, builder, events.NewFakeRecorder(10))
	cctx := newTestControllerContext(t, scheme, r.Client)

	_, requeue, err := r.ensureTLSSecret(cctx, ironicObj)
	require.ErrorContains(t, err, "conflict")
	assert.True(t, requeue)
	first := getTestSecret(t, r.Client, testTLSSecretName)

	ironicObj.Spec.TLS.CertificateName = ""
	_, _, err = r.ensureTLSSecret(cctx, ironicObj)
	require.NoError(t, err)
	assert.Equal(t, testTLSSecretName, ironicObj.Spec.TLS.CertificateName)

	secrets := &corev1.SecretList{}
	require.NoError(t, r.List(t.Context(), secrets))
	assert.Len(t, secrets.Items, 2)
	assert.Equal(t, first.Data, getTestSecret(t, r.Client, testTLSSecretName).Data)
}

func TestEnsureTLSSecret_RenewsOnAddressChange(t *testing.T) {
	scheme := newTestScheme()
	recorder := events.NewFakeRecorder(10)
	ironicObj := newGeneratingIronic()

	r := newTestReconciler(scheme, fake.NewClientBuilder().WithScheme(scheme).WithObjects(ironicObj), recorder)
	generateTestCertificate(t, r, ironicObj)
	drainEvents(recorder)
	ca := getTestSecret(t, r.Client, "test-ironic-tls-ca")
	before := getTestSecret(t, r.Client, testTLSSecretName)

	ironicObj.Spec.Networking.IPAddress = "192.168.0.3"
	cctx := newTestControllerContext(t, scheme, r.Client)
	_, requeue, err := r.ensureTLSSecret(cctx, ironicObj)
	require.NoError(t, err)
	assert.False(t, requeue)

	after := getTestSecret(t, r.Client, testTLSSecretName)
	assert.NotEqual(t, before.Data["tls.crt"], after.Data["tls.crt"])
	assert.Equal(t, ca.Data, getTestSecret(t, r.Client, "test-ironic-tls-ca").Data)
	assert.Equal(t, ca.Data["ca.crt"], after.Data["ca.crt"])

	evts := drainEvents(recorder)
	require.Len(t, evts, 1)
	assert.Contains(t, evts[0], "CertificateRenewed")
	assert.Contains(t, evts[0], "addresses changed")
}

func TestEnsureTLSSecret_RecreatesDeletedSecret(t *testing.T) {
	for _, name := range []string{testTLSSecretName, "test-ironic-tls-ca"} {
		t.Run(name, func(t *testing.T) {
			scheme := newTestScheme()
			ironicObj := newGeneratingIronic()

			recorder := events.NewFakeRecorder(10)
			r := newTestReconciler(scheme, fake.NewClientBuilder().WithScheme(scheme).WithObjects(ironicObj), recorder)
			generateTestCertificate(t, r, ironicObj)
			require.NoError(t, r.Delete(t.Context(), getTestSecret(t, r.Client, name)))
			drainEvents(recorder)

			ironicObj.Spec.TLS.GenerateCertificate = ptr.To(false)
			cctx := newTestControllerContext(t, scheme, r.Client)
			tlsSecret, _, err := r.ensureTLSSecret(cctx, ironicObj)
			require.NoError(t, err)
			assert.Equal(t, getTestSecret(t, r.Client, "test-ironic-tls-ca").Data["ca.crt"], tlsSecret.Data["ca.crt"])
			getTestSecret(t, r.Client, name)

			evts := drainEvents(recorder)
			if name == "test-ironic-tls-ca" {
				assert.True(t, slices.ContainsFunc(evts, func(evt string) bool {
					return strings.HasPrefix(evt, "Warning CAReplaced")
				}), evts)
			}
		})
	}
}

func TestEnsureTLSSecret_RefusesForeignSecrets(t *testing.T) {
	testCases := []struct {
		Scenario        string
		CertificateName string
		Labels          map[string]string
		Owners          []metav1.OwnerReference
	}{
		{
			Scenario: "user secret with the generated name",
			Labels:   environmentLabels(),
		},
		{
			Scenario: "user secret without the environment label",
		},
		{
			Scenario:        "generated label with a wrong owner",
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
			userSecret := &corev1.Secret{
				ObjectMeta: metav1.ObjectMeta{
					Name: testTLSSecretName, Namespace: "test-ns", Labels: tc.Labels, OwnerReferences: tc.Owners,
				},
				Data: map[string][]byte{"tls.crt": []byte("user"), "tls.key": []byte("user")},
			}

			r := newTestReconciler(scheme, fake.NewClientBuilder().WithScheme(scheme).WithStatusSubresource(ironicObj).WithObjects(ironicObj, userSecret), recorder)
			cctx := newTestControllerContext(t, scheme, r.Client)

			_, requeue, err := r.ensureTLSSecret(cctx, ironicObj)
			require.ErrorContains(t, err, "secret test-ns/test-ironic-tls already exists and was not generated for this Ironic")
			assert.True(t, requeue)

			after := getTestSecret(t, r.Client, testTLSSecretName)
			assert.Equal(t, userSecret.Data, after.Data)
			assert.Equal(t, tc.Owners, after.OwnerReferences)
			assert.Contains(t, drainEvents(recorder)[0], "InvalidLinkedResource")
		})
	}
}

func TestEnsureTLSSecret_UserCertificate(t *testing.T) {
	for _, name := range []string{"user-tls", testTLSSecretName} {
		t.Run(name, func(t *testing.T) {
			scheme := newTestScheme()
			ironicObj := newGeneratingIronic()
			ironicObj.Spec.TLS.CertificateName = name
			userSecret := &corev1.Secret{
				ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "test-ns", Labels: environmentLabels()},
				Data:       map[string][]byte{"tls.crt": []byte("user"), "tls.key": []byte("user")},
			}

			r := newTestReconciler(scheme, fake.NewClientBuilder().WithScheme(scheme).WithObjects(ironicObj, userSecret), events.NewFakeRecorder(10))
			cctx := newTestControllerContext(t, scheme, r.Client)

			tlsSecret, requeue, err := r.ensureTLSSecret(cctx, ironicObj)
			require.NoError(t, err)
			assert.False(t, requeue)
			assert.Equal(t, userSecret.Data, tlsSecret.Data)
			assert.NotContains(t, tlsSecret.Labels, ironic.LabelGeneratedCertificate)

			secrets := &corev1.SecretList{}
			require.NoError(t, r.List(t.Context(), secrets))
			assert.Len(t, secrets.Items, 1)
		})
	}
}

func TestEnsureTLSSecret_RegeneratesBothDeletedSecrets(t *testing.T) {
	for _, generate := range []bool{true, false} {
		scheme := newTestScheme()
		ironicObj := newGeneratingIronic()

		recorder := events.NewFakeRecorder(10)
		r := newTestReconciler(scheme, fake.NewClientBuilder().WithScheme(scheme).WithStatusSubresource(ironicObj).WithObjects(ironicObj), recorder)
		generateTestCertificate(t, r, ironicObj)
		oldCA := getTestSecret(t, r.Client, "test-ironic-tls-ca").Data["ca.crt"]
		for _, name := range []string{testTLSSecretName, "test-ironic-tls-ca"} {
			require.NoError(t, r.Delete(t.Context(), getTestSecret(t, r.Client, name)))
		}
		drainEvents(recorder)

		ironicObj.Spec.TLS.GenerateCertificate = ptr.To(generate)
		cctx := newTestControllerContext(t, scheme, r.Client)
		tlsSecret, _, err := r.ensureTLSSecret(cctx, ironicObj)
		if !generate {
			require.ErrorContains(t, err, "cannot load secret test-ns/test-ironic-tls")
			continue
		}
		require.NoError(t, err)
		newCA := getTestSecret(t, r.Client, "test-ironic-tls-ca").Data["ca.crt"]
		assert.NotEqual(t, oldCA, newCA)
		assert.Equal(t, newCA, tlsSecret.Data["ca.crt"])
		assert.True(t, slices.ContainsFunc(drainEvents(recorder), func(evt string) bool {
			return strings.HasPrefix(evt, "Warning CAReplaced")
		}))
	}
}

func TestEnsureTLSSecret_UserCertificateWithGeneratedNameAndHA(t *testing.T) {
	scheme := newTestScheme()
	ironicObj := newGeneratingIronic()
	ironicObj.Spec.TLS.CertificateName = testTLSSecretName
	ironicObj.Spec.HighAvailability = true
	ironicObj.Spec.Networking.IPAddress = ""
	userSecret := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{Name: testTLSSecretName, Namespace: "test-ns", Labels: environmentLabels()},
		Data:       map[string][]byte{"tls.crt": []byte("user"), "tls.key": []byte("user")},
	}

	r := newTestReconciler(scheme, fake.NewClientBuilder().WithScheme(scheme).WithObjects(ironicObj, userSecret), events.NewFakeRecorder(10))
	cctx := newTestControllerContext(t, scheme, r.Client)

	tlsSecret, requeue, err := r.ensureTLSSecret(cctx, ironicObj)
	require.NoError(t, err)
	assert.False(t, requeue)
	assert.Equal(t, userSecret.Data, tlsSecret.Data)
}

func TestEnsureTLSSecret_GeneratedCertificateBecomesInvalid(t *testing.T) {
	testCases := []struct {
		Scenario      string
		Change        func(*metal3api.IronicSpec)
		ExpectedError string
	}{
		{
			Scenario:      "address removed",
			Change:        func(spec *metal3api.IronicSpec) { spec.Networking.IPAddress = "" },
			ExpectedError: "tls.generateCertificate requires networking.ipAddress",
		},
		{
			Scenario:      "high availability enabled",
			Change:        func(spec *metal3api.IronicSpec) { spec.HighAvailability = true },
			ExpectedError: "not supported with highAvailability",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.Scenario, func(t *testing.T) {
			scheme := newTestScheme()
			ironicObj := newGeneratingIronic()

			recorder := events.NewFakeRecorder(10)
			r := newTestReconciler(scheme, fake.NewClientBuilder().WithScheme(scheme).WithStatusSubresource(ironicObj).WithObjects(ironicObj), recorder)
			generateTestCertificate(t, r, ironicObj)
			before := getTestSecret(t, r.Client, testTLSSecretName)
			drainEvents(recorder)

			ironicObj.Spec.TLS.GenerateCertificate = ptr.To(false)
			tc.Change(&ironicObj.Spec)
			cctx := newTestControllerContext(t, scheme, r.Client)
			_, requeue, err := r.ensureTLSSecret(cctx, ironicObj)
			require.ErrorContains(t, err, tc.ExpectedError)
			assert.True(t, requeue)
			assert.Equal(t, before.Data, getTestSecret(t, r.Client, testTLSSecretName).Data)
			assert.Contains(t, drainEvents(recorder), "Warning CertificateError "+err.Error())
		})
	}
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

func TestEnsureTLSSecret_UserSecretReplacesGenerated(t *testing.T) {
	scheme := newTestScheme()
	ironicObj := newGeneratingIronic()

	r := newTestReconciler(scheme, fake.NewClientBuilder().WithScheme(scheme).WithObjects(ironicObj), events.NewFakeRecorder(10))
	generateTestCertificate(t, r, ironicObj)
	require.NoError(t, r.Delete(t.Context(), getTestSecret(t, r.Client, testTLSSecretName)))
	userSecret := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{Name: testTLSSecretName, Namespace: "test-ns", Labels: environmentLabels()},
		Data:       map[string][]byte{"tls.crt": []byte("user"), "tls.key": []byte("user")},
	}
	require.NoError(t, r.Create(t.Context(), userSecret))

	cctx := newTestControllerContext(t, scheme, r.Client)
	tlsSecret, requeue, err := r.ensureTLSSecret(cctx, ironicObj)
	require.NoError(t, err)
	assert.False(t, requeue)
	assert.Equal(t, userSecret.Data, tlsSecret.Data)

	result, err := r.certificateCheckResult(cctx, ironicObj)
	require.NoError(t, err)
	assert.Zero(t, result.RequeueAfter)
}

func TestCertificateCheckResult(t *testing.T) {
	scheme := newTestScheme()
	ironicObj := newGeneratingIronic()

	r := newTestReconciler(scheme, fake.NewClientBuilder().WithScheme(scheme).WithObjects(ironicObj), events.NewFakeRecorder(10))
	cctx := newTestControllerContext(t, scheme, r.Client)

	result, err := r.certificateCheckResult(cctx, ironicObj)
	require.NoError(t, err)
	assert.Zero(t, result.RequeueAfter)

	generateTestCertificate(t, r, ironicObj)
	result, err = r.certificateCheckResult(cctx, ironicObj)
	require.NoError(t, err)
	assert.Equal(t, time.Hour, result.RequeueAfter)
}
