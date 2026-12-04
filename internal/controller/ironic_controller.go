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

package controller

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/go-logr/logr"
	monitoringv1 "github.com/prometheus-operator/prometheus-operator/pkg/apis/monitoring/v1"
	appsv1 "k8s.io/api/apps/v1"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	apiequality "k8s.io/apimachinery/pkg/api/equality"
	k8serrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/tools/events"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/builder"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"

	metal3api "github.com/metal3-io/ironic-standalone-operator/api/v1alpha1"
	"github.com/metal3-io/ironic-standalone-operator/pkg/ironic"
	"github.com/metal3-io/ironic-standalone-operator/pkg/secretutils"
)

// IronicReconciler reconciles a Ironic object.
type IronicReconciler struct {
	client.Client
	KubeClient    kubernetes.Interface
	APIReader     client.Reader
	Scheme        *runtime.Scheme
	Log           logr.Logger
	Domain        string
	VersionInfo   ironic.VersionInfo
	EventRecorder events.EventRecorder
}

const (
	eventReasonVersionError      = "VersionError"
	eventReasonDowngradeRejected = "DowngradeRejected"
	eventReasonVersionChange     = "VersionChange"
	eventReasonIronicReady       = "IronicReady"
	eventReasonIronicNotReady    = "IronicNotReady"
	eventReasonInvalidLinkedRes  = "InvalidLinkedResource"
	eventReasonAPISecretCreated  = "APISecretCreated"
	eventReasonCertificateNew    = "CertificateGenerated"
	eventReasonCertificateRenew  = "CertificateRenewed"
	eventReasonCAReplaced        = "CAReplaced"
	eventReasonCertificateError  = "CertificateError"
	eventActionReconciling       = "Reconciling"

	certificateCheckInterval = time.Hour
)

//+kubebuilder:rbac:groups=ironic.metal3.io,resources=ironics,verbs=get;list;watch;create;update;patch;delete
//+kubebuilder:rbac:groups=ironic.metal3.io,resources=ironics/status,verbs=get;update;patch
//+kubebuilder:rbac:groups=ironic.metal3.io,resources=ironics/finalizers,verbs=update
//+kubebuilder:rbac:groups=apps,resources=daemonsets,verbs=get;list;watch;create;update;patch;delete
//+kubebuilder:rbac:groups=apps,resources=deployments,verbs=get;list;watch;create;update;patch;delete
//+kubebuilder:rbac:groups=batch,resources=jobs,verbs=get;list;watch;create;update;patch;delete
//+kubebuilder:rbac:groups="",resources=services,verbs=get;list;watch;create;update;patch;delete
//+kubebuilder:rbac:groups="networking.k8s.io",resources=ingresses,verbs=get;list;watch;create;update;patch;delete
//+kubebuilder:rbac:groups="",resources=secrets,verbs=get;list;watch;create;update;delete
//+kubebuilder:rbac:groups="",resources=configmaps,verbs=get;list;watch;update
//+kubebuilder:rbac:groups=monitoring.coreos.com,resources=servicemonitors,verbs=get;list;watch;create;update;patch;delete
//+kubebuilder:rbac:groups="",resources=events,verbs=create;patch

// Reconcile is part of the main kubernetes reconciliation loop which aims to
// move the current state of the cluster closer to the desired state.
func (r *IronicReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	logger := r.Log.WithValues("Ironic", req.NamespacedName)
	logger.Info("starting reconcile")

	cctx := ironic.ControllerContext{
		Context:     ctx,
		Client:      r.Client,
		KubeClient:  r.KubeClient,
		Scheme:      r.Scheme,
		Logger:      logger,
		Domain:      r.Domain,
		VersionInfo: r.VersionInfo,
	}

	ironicConf, err := getIronic(cctx, req.NamespacedName)
	if ironicConf == nil || err != nil {
		return ctrl.Result{}, err
	}

	changed, err := r.handleIronic(cctx, ironicConf)
	if err != nil {
		cctx.Logger.Error(err, "reconcile failed, will retry")
		return ctrl.Result{}, err
	}
	if changed {
		return ctrl.Result{Requeue: true}, nil
	}

	logger.Info("object has been fully reconciled")
	return certificateCheckResult(ironicConf), nil
}

// certificateCheckResult requeues a managed certificate hourly, so it is renewed in time.
func certificateCheckResult(ironicConf *metal3api.Ironic) ctrl.Result {
	if !ironic.IsCertificateManaged(ironicConf) {
		return ctrl.Result{}
	}
	return ctrl.Result{RequeueAfter: certificateCheckInterval}
}

func (r *IronicReconciler) setNotReady(cctx ironic.ControllerContext, ironicConf *metal3api.Ironic, reason, message string) error {
	setCondition(&ironicConf.Status.Conditions, ironicConf.Generation,
		false, reason, message)

	err := cctx.Client.Status().Update(cctx.Context, ironicConf)
	if err != nil {
		cctx.Logger.Error(err, "potentially transient error when updating conditions")
	}
	return err
}

func (r *IronicReconciler) recordEventf(regarding runtime.Object, eventType, reason, note string, args ...interface{}) {
	if r.EventRecorder == nil {
		return
	}
	r.EventRecorder.Eventf(regarding, nil, eventType, reason, eventActionReconciling, note, args...)
}

func (r *IronicReconciler) handleIronic(cctx ironic.ControllerContext, ironicConf *metal3api.Ironic) (requeue bool, err error) {
	if ironicConf.DeletionTimestamp.IsZero() {
		requeue, err = ensureFinalizer(cctx, ironicConf)
		if requeue || err != nil {
			return requeue, err
		}
	} else {
		return r.cleanUp(cctx, ironicConf)
	}

	versionInfo, err := cctx.VersionInfo.WithIronicOverrides(ironicConf)
	if err != nil {
		// This condition requires a user's intervention
		_ = r.setNotReady(cctx, ironicConf, metal3api.IronicReasonFailed, err.Error())
		r.recordEventf(ironicConf, corev1.EventTypeWarning, eventReasonVersionError, "Failed to process version: %v", err)
		return true, err
	}
	cctx.VersionInfo = versionInfo

	actuallyRequestedVersion := cctx.VersionInfo.InstalledVersion.String()
	if actuallyRequestedVersion != ironicConf.Status.InstalledVersion && actuallyRequestedVersion != ironicConf.Status.RequestedVersion {
		// Ironic does not support downgrades when a real external database is used.
		if ironicConf.Status.InstalledVersion != "" && ironicConf.Spec.Database != nil {
			var parsedVersion metal3api.Version
			parsedVersion, err = metal3api.ParseVersion(ironicConf.Status.InstalledVersion)
			if err != nil {
				return false, err
			}

			// NOTE(dtantsur): allow upgrades from latest to a numeric version.
			// This requires a user to ensure that the new version is actually newer, but it's a valid scenario.
			if !parsedVersion.IsLatest() && cctx.VersionInfo.InstalledVersion.Compare(parsedVersion) < 0 {
				cctx.Logger.Info("refusing to downgrade Ironic", "InstalledVersion", ironicConf.Status.InstalledVersion, "RequestedVersion", actuallyRequestedVersion)
				_ = r.setNotReady(cctx, ironicConf, metal3api.IronicReasonFailed, "Ironic does not support downgrades with an external database")
				r.recordEventf(ironicConf, corev1.EventTypeWarning, eventReasonDowngradeRejected, "Downgrade from %s to %s is not supported with external database", ironicConf.Status.InstalledVersion, actuallyRequestedVersion)
				return false, nil
			}
		}
		cctx.Logger.Info("new version requested", "InstalledVersion", ironicConf.Status.InstalledVersion, "RequestedVersion", actuallyRequestedVersion)
		ironicConf.Status.RequestedVersion = actuallyRequestedVersion
		err = r.setNotReady(cctx, ironicConf, metal3api.IronicReasonInProgress, "new version requested")
		if err != nil {
			return requeue, err
		}
		r.recordEventf(ironicConf, corev1.EventTypeNormal, eventReasonVersionChange, "Version change requested from %s to %s", ironicConf.Status.InstalledVersion, actuallyRequestedVersion)
	}

	apiSecret, requeue, err := r.ensureAPISecret(cctx, ironicConf)
	if requeue || err != nil {
		return requeue, err
	}

	for _, warning := range ironic.ValidationWarnings(&ironicConf.Spec) {
		cctx.Logger.Info("WARNING: " + warning)
	}

	tlsSecret, requeue, err := r.ensureTLSSecret(cctx, ironicConf)
	if requeue || err != nil {
		return requeue, err
	}

	var bmcCASecret *corev1.Secret
	var bmcCAConfigMap *corev1.ConfigMap
	if bmcCARef := ironic.GetBMCCA(&ironicConf.Spec.TLS); bmcCARef != nil {
		switch bmcCARef.Kind {
		case metal3api.ResourceKindSecret:
			bmcCASecret, requeue, err = r.getAndUpdateSecret(cctx, ironicConf, bmcCARef.Name)
		case metal3api.ResourceKindConfigMap:
			bmcCAConfigMap, requeue, err = r.getConfigMap(cctx, ironicConf, bmcCARef.Name)
		default:
			err = fmt.Errorf("unexpected resource kind %q", bmcCARef.Kind)
		}
		if requeue || err != nil {
			return requeue, err
		}
	}

	var trustedCASecret *corev1.Secret
	var trustedCAConfigMap *corev1.ConfigMap
	if trustedCARef := ironic.GetTrustedCA(&ironicConf.Spec.TLS); trustedCARef != nil {
		switch trustedCARef.Kind {
		case metal3api.ResourceKindSecret:
			trustedCASecret, requeue, err = r.getAndUpdateSecret(cctx, ironicConf, trustedCARef.Name)
		case metal3api.ResourceKindConfigMap:
			trustedCAConfigMap, requeue, err = r.getConfigMap(cctx, ironicConf, trustedCARef.Name)
		default:
			err = fmt.Errorf("unexpected resource kind %q", trustedCARef.Kind)
		}
		if requeue || err != nil {
			return requeue, err
		}
	}

	switchConfigSecret, switchCredentialsSecret, err := ironic.EnsureNetworkingSwitchSecrets(cctx, ironicConf, r.APIReader)
	if err != nil {
		// Only missing-label and NotFound errors require user intervention.
		// Other errors are transient and should just be retried.
		var missingLabelErr *secretutils.MissingLabelError
		if errors.As(err, &missingLabelErr) || k8serrors.IsNotFound(err) {
			_ = r.setNotReady(cctx, ironicConf, metal3api.IronicReasonFailed, err.Error())
			r.recordEventf(ironicConf, corev1.EventTypeWarning, eventReasonInvalidLinkedRes, "%v", err)
		}
		return requeue, err
	}

	resources := ironic.Resources{
		Ironic:                  ironicConf,
		APISecret:               apiSecret,
		TLSSecret:               tlsSecret,
		BMCCASecret:             bmcCASecret,
		BMCCAConfigMap:          bmcCAConfigMap,
		TrustedCASecret:         trustedCASecret,
		TrustedCAConfigMap:      trustedCAConfigMap,
		SwitchConfigSecret:      switchConfigSecret,
		SwitchCredentialsSecret: switchCredentialsSecret,
	}

	if versionErr := ironic.CheckVersion(resources, cctx.VersionInfo.InstalledVersion); versionErr != nil {
		_ = r.setNotReady(cctx, ironicConf, metal3api.IronicReasonFailed, versionErr.Error())
		r.recordEventf(ironicConf, corev1.EventTypeWarning, eventReasonVersionError, "%v", versionErr)
		return false, nil
	}

	mountedSecrets, err := r.mountedSecrets(cctx, ironicConf, resources)
	if err != nil {
		return true, err
	}
	if err = ironic.CheckGeneratedCAUse(mountedSecrets...); err != nil {
		_ = r.setNotReady(cctx, ironicConf, metal3api.IronicReasonFailed, err.Error())
		r.recordEventf(ironicConf, corev1.EventTypeWarning, eventReasonInvalidLinkedRes, "%v", err)
		return false, nil
	}

	// Manage networking service deployment
	networkingStatus, err := ironic.EnsureIronicNetworking(cctx, resources)
	if err != nil {
		cctx.Logger.Error(err, "failed to ensure networking service")
		return requeue, err
	}
	if !networkingStatus.IsReady() {
		cctx.Logger.Info(networkingStatus.String())
		return true, nil
	}

	status, err := ironic.EnsureIronic(cctx, resources)
	if err != nil {
		cctx.Logger.Error(err, "potentially transient error, will retry")
		return requeue, err
	}

	return r.updateIronicStatus(cctx, ironicConf, status, actuallyRequestedVersion)
}

func (r *IronicReconciler) updateIronicStatus(cctx ironic.ControllerContext, ironicConf *metal3api.Ironic, status ironic.Status, requestedVersion string) (bool, error) {
	newStatus := ironicConf.Status.DeepCopy()
	oldReady := isStatusReady(&ironicConf.Status)
	setConditionsFromStatus(cctx, status, &newStatus.Conditions, ironicConf.Generation, "ironic")
	requeue := status.NeedsRequeue()
	if status.IsReady() {
		newStatus.InstalledVersion = requestedVersion
	}
	newReady := isStatusReady(newStatus)

	if !apiequality.Semantic.DeepEqual(newStatus, &ironicConf.Status) {
		cctx.Logger.Info("updating status", "Status", newStatus)
		ironicConf.Status = *newStatus
		err := cctx.Client.Status().Update(cctx.Context, ironicConf)
		if err == nil {
			if newReady && !oldReady {
				r.recordEventf(ironicConf, corev1.EventTypeNormal, eventReasonIronicReady, "Ironic deployment is now ready")
			} else if !newReady && oldReady {
				readyCond := meta.FindStatusCondition(newStatus.Conditions, string(metal3api.IronicStatusReady))
				msg := status.String()
				if readyCond != nil {
					msg = readyCond.Message
				}
				r.recordEventf(ironicConf, corev1.EventTypeWarning, eventReasonIronicNotReady, "%s", msg)
			}
		}
		return requeue, err
	}
	return requeue, nil
}

// Get a secret and update its owner references using SecretManager.
// This ensures the secret is labeled for cache filtering and has owner references set.
// Only returns a valid pointer if requeue is false and err is nil.
func (r *IronicReconciler) getAndUpdateSecret(cctx ironic.ControllerContext, ironicConf *metal3api.Ironic, secretName string) (secret *corev1.Secret, requeue bool, err error) {
	namespacedName := types.NamespacedName{
		Namespace: ironicConf.Namespace,
		Name:      secretName,
	}

	secretManager := secretutils.NewSecretManager(cctx.Context, cctx.Logger, cctx.Client, r.APIReader)
	secret, err = secretManager.AcquireSecret(namespacedName, ironicConf, cctx.Scheme)
	if err != nil {
		wrappedErr := fmt.Errorf("cannot load secret %s/%s: %w", ironicConf.Namespace, secretName, err)
		// Only missing-label and NotFound errors require user intervention.
		// Other errors are transient and should just be retried.
		var missingLabelErr *secretutils.MissingLabelError
		if errors.As(err, &missingLabelErr) || k8serrors.IsNotFound(err) {
			_ = r.setNotReady(cctx, ironicConf, metal3api.IronicReasonFailed, wrappedErr.Error())
			if errors.As(err, &missingLabelErr) {
				r.recordEventf(ironicConf, corev1.EventTypeWarning, eventReasonInvalidLinkedRes, "secret %s/%s is invalid: %v", ironicConf.Namespace, secretName, err)
			} else if k8serrors.IsNotFound(err) {
				r.recordEventf(ironicConf, corev1.EventTypeWarning, eventReasonInvalidLinkedRes, "secret %s/%s not found", ironicConf.Namespace, secretName)
			}
		}
		return nil, true, wrappedErr
	}

	return secret, false, nil
}

// Get a user-provided configmap.
// Only returns a valid pointer if requeue is false and err is nil.
func (r *IronicReconciler) getConfigMap(cctx ironic.ControllerContext, ironicConf *metal3api.Ironic, configMapName string) (configMap *corev1.ConfigMap, requeue bool, err error) {
	namespacedName := types.NamespacedName{
		Namespace: ironicConf.Namespace,
		Name:      configMapName,
	}

	secretManager := secretutils.NewSecretManager(cctx.Context, cctx.Logger, cctx.Client, r.APIReader)
	configMap, err = secretManager.ObtainConfigMap(namespacedName)
	if err != nil {
		wrappedErr := fmt.Errorf("cannot load configmap %s/%s: %w", ironicConf.Namespace, configMapName, err)
		// Only missing-label and NotFound errors require user intervention.
		// Other errors are transient and should just be retried.
		var missingLabelErr *secretutils.MissingLabelError
		if errors.As(err, &missingLabelErr) || k8serrors.IsNotFound(err) {
			_ = r.setNotReady(cctx, ironicConf, metal3api.IronicReasonFailed, wrappedErr.Error())
			if errors.As(err, &missingLabelErr) {
				r.recordEventf(ironicConf, corev1.EventTypeWarning, eventReasonInvalidLinkedRes, "configmap %s/%s is invalid: %v", ironicConf.Namespace, configMapName, err)
			} else if k8serrors.IsNotFound(err) {
				r.recordEventf(ironicConf, corev1.EventTypeWarning, eventReasonInvalidLinkedRes, "configmap %s/%s not found", ironicConf.Namespace, configMapName)
			}
		}
		return nil, true, wrappedErr
	}

	return configMap, false, nil
}

func (r *IronicReconciler) ensureAPISecret(cctx ironic.ControllerContext, ironicConf *metal3api.Ironic) (apiSecret *corev1.Secret, requeue bool, err error) {
	if ironicConf.Spec.APICredentialsName == "" {
		apiSecret, err = generateSecret(cctx, ironicConf, &ironicConf.ObjectMeta, "service", true)
		if err != nil {
			_ = r.setNotReady(cctx, ironicConf, metal3api.IronicReasonFailed, err.Error())
			return nil, true, err
		}

		cctx.Logger.Info("updating Ironic to use the newly generated secret", "Secret", apiSecret.Name)
		ironicConf.Spec.APICredentialsName = apiSecret.Name
		err = cctx.Client.Update(cctx.Context, ironicConf)
		if err != nil {
			// Considering this a transient error
			return nil, true, fmt.Errorf("cannot update the new API credentials secret: %w", err)
		}
		r.recordEventf(ironicConf, corev1.EventTypeNormal, eventReasonAPISecretCreated, "Created new API credentials secret: %s", apiSecret.Name)

		requeue = true
		return apiSecret, requeue, err
	}

	apiSecret, requeue, err = r.getAndUpdateSecret(cctx, ironicConf, ironicConf.Spec.APICredentialsName)
	if requeue || err != nil {
		return nil, requeue, err
	}

	requeue, err = ironic.UpdateSecret(apiSecret, cctx.Logger)
	if err != nil {
		_ = r.setNotReady(cctx, ironicConf, metal3api.IronicReasonFailed, err.Error())
		return nil, true, err
	}
	if requeue {
		cctx.Logger.Info("updating htpasswd", "Secret", apiSecret.Name)
		err = cctx.Client.Update(cctx.Context, apiSecret)
	}

	return apiSecret, requeue, err
}

func (r *IronicReconciler) ensureTLSSecret(cctx ironic.ControllerContext, ironicConf *metal3api.Ironic) (tlsSecret *corev1.Secret, requeue bool, err error) {
	tlsConf := &ironicConf.Spec.TLS
	if ironic.ShouldGenerateCertificate(tlsConf) {
		tlsSecret, err = r.ensureGeneratedCertificate(cctx, ironicConf)
		if err != nil {
			return nil, true, err
		}

		cctx.Logger.Info("updating Ironic to use the generated certificate", "Secret", tlsSecret.Name)
		tlsConf.CertificateName = tlsSecret.Name
		err = cctx.Client.Update(cctx.Context, ironicConf)
		if err != nil {
			return nil, true, fmt.Errorf("cannot update Ironic to use the generated certificate: %w", err)
		}
		return tlsSecret, true, nil
	}

	if tlsConf.CertificateName == "" {
		return nil, false, nil
	}

	if ironic.IsCertificateManaged(ironicConf) {
		var generated bool
		generated, err = r.hasGeneratedCertificate(cctx, ironicConf)
		if err != nil {
			return nil, true, err
		}
		if generated {
			tlsSecret, err = r.ensureGeneratedCertificate(cctx, ironicConf)
			return tlsSecret, err != nil, err
		}
	}

	return r.getAndUpdateSecret(cctx, ironicConf, tlsConf.CertificateName)
}

func (r *IronicReconciler) readSecret(cctx ironic.ControllerContext, ironicConf *metal3api.Ironic, name string) (*corev1.Secret, error) {
	secret := &corev1.Secret{}
	err := r.APIReader.Get(cctx.Context, types.NamespacedName{Namespace: ironicConf.Namespace, Name: name}, secret)
	if k8serrors.IsNotFound(err) {
		return nil, nil //nolint:nilnil // a missing secret is not an error here
	}
	if err != nil {
		return nil, fmt.Errorf("cannot load secret %s/%s: %w", ironicConf.Namespace, name, err)
	}
	return secret, nil
}

// mountedSecrets returns the secrets that Ironic workloads mount, including the database ones.
func (r *IronicReconciler) mountedSecrets(cctx ironic.ControllerContext, ironicConf *metal3api.Ironic, resources ironic.Resources) ([]*corev1.Secret, error) {
	secrets := []*corev1.Secret{
		resources.APISecret, resources.TLSSecret, resources.BMCCASecret, resources.TrustedCASecret,
		resources.SwitchConfigSecret, resources.SwitchCredentialsSecret,
	}
	if db := ironicConf.Spec.Database; db != nil {
		for _, name := range []string{db.CredentialsName, db.TLSCertificateName} {
			if name == "" {
				continue
			}
			secret, err := r.readSecret(cctx, ironicConf, name)
			if err != nil {
				return nil, err
			}
			secrets = append(secrets, secret)
		}
	}
	return secrets, nil
}

func (r *IronicReconciler) notGeneratedError(cctx ironic.ControllerContext, ironicConf *metal3api.Ironic, name string) error {
	err := fmt.Errorf("secret %s/%s already exists and was not generated for this Ironic", ironicConf.Namespace, name)
	_ = r.setNotReady(cctx, ironicConf, metal3api.IronicReasonFailed, err.Error())
	r.recordEventf(ironicConf, corev1.EventTypeWarning, eventReasonInvalidLinkedRes, "%v", err)
	return err
}

func (r *IronicReconciler) getGeneratedSecret(cctx ironic.ControllerContext, ironicConf *metal3api.Ironic, name string) (*corev1.Secret, error) {
	secret, err := r.readSecret(cctx, ironicConf, name)
	if err != nil || secret == nil {
		return nil, err
	}
	if !ironic.IsGeneratedSecret(secret, ironicConf) {
		return nil, r.notGeneratedError(cctx, ironicConf, name)
	}
	return secret, nil
}

func (r *IronicReconciler) hasGeneratedCertificate(cctx ironic.ControllerContext, ironicConf *metal3api.Ironic) (bool, error) {
	name := ironic.GeneratedTLSSecretName(ironicConf)
	secret, err := r.readSecret(cctx, ironicConf, name)
	if err != nil {
		return false, err
	}
	if secret == nil {
		// The CA proves that a deleted server certificate was generated.
		name = ironic.GeneratedCASecretName(ironicConf)
		if secret, err = r.readSecret(cctx, ironicConf, name); err != nil {
			return false, err
		}
		if secret == nil {
			// Both are gone: regenerate, generation is still requested.
			return true, nil
		}
	}
	if secret.Labels[ironic.LabelGeneratedCertificate] == "" {
		return false, nil
	}
	if !ironic.IsGeneratedSecret(secret, ironicConf) {
		return false, r.notGeneratedError(cctx, ironicConf, name)
	}
	return true, nil
}

func (r *IronicReconciler) ensureGeneratedCertificate(cctx ironic.ControllerContext, ironicConf *metal3api.Ironic) (*corev1.Secret, error) {
	if err := ironic.CheckCertificateGeneration(&ironicConf.Spec); err != nil {
		_ = r.setNotReady(cctx, ironicConf, metal3api.IronicReasonFailed, err.Error())
		r.recordEventf(ironicConf, corev1.EventTypeWarning, eventReasonCertificateError, "%v", err)
		return nil, err
	}

	caName := ironic.GeneratedCASecretName(ironicConf)
	caSecret, err := r.getGeneratedSecret(cctx, ironicConf, caName)
	if err != nil {
		return nil, err
	}
	tlsName := ironic.GeneratedTLSSecretName(ironicConf)
	tlsSecret, err := r.getGeneratedSecret(cctx, ironicConf, tlsName)
	if err != nil {
		return nil, err
	}

	now := time.Now()
	caMissing := caSecret == nil
	caSecret, err = r.saveGeneratedSecret(cctx, ironicConf, caSecret, caName, corev1.SecretTypeOpaque,
		corev1.EventTypeWarning, eventReasonCAReplaced,
		func(secret *corev1.Secret) (string, error) { return ironic.UpdateCASecret(secret, ironicConf, now) })
	if err != nil {
		return nil, err
	}
	if caMissing && (tlsSecret != nil || ironicConf.Spec.TLS.CertificateName == tlsName) {
		r.recordEventf(ironicConf, corev1.EventTypeWarning, eventReasonCAReplaced, "Created a new CA in secret %s, clients must trust the new ca.crt", caName)
	}

	dnsNames, ips := ironic.CertificateSANs(ironicConf, cctx.Domain)
	return r.saveGeneratedSecret(cctx, ironicConf, tlsSecret, tlsName, corev1.SecretTypeTLS,
		corev1.EventTypeNormal, eventReasonCertificateRenew,
		func(secret *corev1.Secret) (string, error) {
			return ironic.UpdateServerCertificate(secret, caSecret, dnsNames, ips, now)
		})
}

func (r *IronicReconciler) saveGeneratedSecret(cctx ironic.ControllerContext, ironicConf *metal3api.Ironic, secret *corev1.Secret, name string, secretType corev1.SecretType, updateEventType, updateEventReason string, update func(*corev1.Secret) (string, error)) (*corev1.Secret, error) {
	isNew := secret == nil
	if isNew {
		secret = ironic.NewGeneratedSecret(ironicConf, name, secretType)
		if err := controllerutil.SetOwnerReference(ironicConf, secret, cctx.Scheme); err != nil {
			return nil, err
		}
	}

	reason, err := update(secret)
	if err != nil || reason == "" {
		return secret, err
	}

	if isNew {
		cctx.Logger.Info("creating a generated certificate", "Secret", name)
		if err = cctx.Client.Create(cctx.Context, secret); err != nil {
			return nil, fmt.Errorf("cannot create secret %s/%s: %w", secret.Namespace, name, err)
		}
		r.recordEventf(ironicConf, corev1.EventTypeNormal, eventReasonCertificateNew, "Generated secret %s", name)
		return secret, nil
	}

	cctx.Logger.Info("updating a generated certificate", "Secret", name, "Reason", reason)
	if err = cctx.Client.Update(cctx.Context, secret); err != nil {
		return nil, fmt.Errorf("cannot update secret %s/%s: %w", secret.Namespace, name, err)
	}
	r.recordEventf(ironicConf, updateEventType, updateEventReason, "Updated secret %s: %s", name, reason)
	return secret, nil
}

func (r *IronicReconciler) cleanUp(cctx ironic.ControllerContext, ironicConf *metal3api.Ironic) (bool, error) {
	if !slices.Contains(ironicConf.Finalizers, IronicFinalizer) {
		return false, nil
	}

	err := ironic.RemoveIronic(cctx, ironicConf)
	if err != nil {
		return false, err
	}

	if err := ironic.RemoveIronicNetworking(cctx, ironicConf); err != nil {
		return false, err
	}

	// This must be the last action.
	return removeFinalizer(cctx, ironicConf)
}

// SetupWithManager sets up the controller with the Manager.
func (r *IronicReconciler) SetupWithManager(mgr ctrl.Manager) error {
	builder := ctrl.NewControllerManagedBy(mgr).
		For(&metal3api.Ironic{}).
		Owns(&corev1.Secret{}, builder.MatchEveryOwner).
		Owns(&corev1.Service{}).
		Owns(&appsv1.DaemonSet{}).
		Owns(&appsv1.Deployment{}).
		Owns(&batchv1.Job{})

	hasServiceMonitor, err := clusterHasCRD(mgr, &monitoringv1.ServiceMonitor{})
	if err != nil {
		return err
	}

	if hasServiceMonitor {
		builder = builder.Owns(&monitoringv1.ServiceMonitor{})
	} else {
		r.Log.Info("WARNING: ServiceMonitor resources are not available and will not be reconciled")
	}

	return builder.Complete(r)
}
