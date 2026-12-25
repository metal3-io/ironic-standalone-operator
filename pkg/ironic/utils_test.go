package ironic

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/equality"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/intstr"
	"k8s.io/utils/ptr"

	metal3api "github.com/metal3-io/ironic-standalone-operator/api/v1alpha1"
)

func TestBuildEndpoints(t *testing.T) {
	testCases := []struct {
		Scenario string

		IPs          []string
		Port         int
		IncludeProto string

		Expected []string
	}{
		{
			Scenario: "non-standard-port-no-protocol",

			IPs:          []string{"2001:db8::42", "192.0.2.42"},
			Port:         6385,
			IncludeProto: "",

			Expected: []string{"192.0.2.42:6385", "[2001:db8::42]:6385"},
		},
		{
			Scenario: "non-standard-port-with-protocol",

			IPs:          []string{"2001:db8::42", "192.0.2.42"},
			Port:         6385,
			IncludeProto: "http",

			Expected: []string{"http://192.0.2.42:6385", "http://[2001:db8::42]:6385"},
		},
		{
			Scenario: "http-with-protocol",

			IPs:          []string{"2001:db8::42", "192.0.2.42"},
			Port:         80,
			IncludeProto: "http",

			Expected: []string{"http://192.0.2.42", "http://[2001:db8::42]"},
		},
		{
			Scenario: "https-with-protocol",

			IPs:          []string{"2001:db8::42", "192.0.2.42"},
			Port:         443,
			IncludeProto: "https",

			Expected: []string{"https://192.0.2.42", "https://[2001:db8::42]"},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.Scenario, func(t *testing.T) {
			result := buildEndpoints(tc.IPs, tc.Port, tc.IncludeProto)
			assert.Equal(t, tc.Expected, result)
		})
	}
}

func TestAddDataVolumes(t *testing.T) {
	podTemplate := corev1.PodTemplateSpec{
		Spec: corev1.PodSpec{
			Containers: []corev1.Container{
				{
					Name: "c1",
					VolumeMounts: []corev1.VolumeMount{
						{
							Name:      "other-volume",
							MountPath: "/other",
						},
					},
				},
				{
					Name: "c2",
				},
			},
			Volumes: []corev1.Volume{
				{
					Name: "other-volume",
					VolumeSource: corev1.VolumeSource{
						EmptyDir: &corev1.EmptyDirVolumeSource{},
					},
				},
			},
		},
	}
	updated := addDataVolumes(podTemplate)

	volumeNames := make([]string, 0, len(updated.Spec.Volumes))
	for _, vol := range updated.Spec.Volumes {
		assert.NotNil(t, vol.EmptyDir)
		volumeNames = append(volumeNames, vol.Name)
	}
	slices.Sort(volumeNames)
	assert.Equal(t,
		[]string{"c1-conf", "c2-conf", "ironic-data", "ironic-tmp", "other-volume"},
		volumeNames)

	for _, cont := range updated.Spec.Containers {
		referencedVolumeNames := make([]string, 0, len(cont.VolumeMounts))
		mountPaths := make([]string, 0, len(cont.VolumeMounts))
		for _, vmount := range cont.VolumeMounts {
			if vmount.MountPath == "/conf" {
				// Ensure configuration is not shared between containers
				assert.Contains(t, vmount.Name, cont.Name)
			}
			// Sanity checks on volumes and mounts
			assert.Contains(t, volumeNames, vmount.Name)
			assert.NotContains(t, referencedVolumeNames, vmount.Name)
			referencedVolumeNames = append(referencedVolumeNames, vmount.Name)
			mountPaths = append(mountPaths, vmount.MountPath)
			assert.False(t, vmount.ReadOnly)
			assert.Empty(t, vmount.SubPath)
		}
		expectedMountPaths := []string{"/conf", "/data", "/tmp"}
		if cont.Name == "c1" {
			expectedMountPaths = append(expectedMountPaths, "/other")
		}
		slices.Sort(expectedMountPaths)
		slices.Sort(mountPaths)
		assert.Equal(t, expectedMountPaths, mountPaths)
	}
}

func TestApplyContainerOverrides(t *testing.T) {
	testCases := []struct {
		Scenario string

		Existing  []corev1.Container
		Overrides []corev1.Container

		ExpectedNames []string
		Expected      []corev1.Container
	}{
		{
			Scenario: "No overrides",
			Existing: []corev1.Container{
				{Name: "c1", Image: "image1"},
				{Name: "c2", Image: "image2"},
			},
			Overrides: nil,

			ExpectedNames: []string{"c1", "c2"},
			Expected: []corev1.Container{
				{Name: "c1", Image: "image1"},
				{Name: "c2", Image: "image2"},
			},
		},
		{
			Scenario: "Empty overrides",
			Existing: []corev1.Container{
				{Name: "c1", Image: "image1"},
			},
			Overrides: []corev1.Container{},

			ExpectedNames: []string{"c1"},
			Expected: []corev1.Container{
				{Name: "c1", Image: "image1"},
			},
		},
		{
			Scenario: "Replace existing container",
			Existing: []corev1.Container{
				{Name: "c1", Image: "image1"},
				{Name: "c2", Image: "image2"},
			},
			Overrides: []corev1.Container{
				{Name: "c2", Image: "new-image2"},
			},

			ExpectedNames: []string{"c1", "c2"},
			Expected: []corev1.Container{
				{Name: "c1", Image: "image1"},
				{Name: "c2", Image: "new-image2"},
			},
		},
		{
			Scenario: "Append new container",
			Existing: []corev1.Container{
				{Name: "c1", Image: "image1"},
			},
			Overrides: []corev1.Container{
				{Name: "c3", Image: "image3"},
			},

			ExpectedNames: []string{"c1", "c3"},
			Expected: []corev1.Container{
				{Name: "c1", Image: "image1"},
				{Name: "c3", Image: "image3"},
			},
		},
		{
			Scenario: "Replace and append",
			Existing: []corev1.Container{
				{Name: "c1", Image: "image1"},
				{Name: "c2", Image: "image2"},
			},
			Overrides: []corev1.Container{
				{Name: "c1", Image: "new-image1"},
				{Name: "c3", Image: "image3"},
			},

			ExpectedNames: []string{"c1", "c2", "c3"},
			Expected: []corev1.Container{
				{Name: "c1", Image: "new-image1"},
				{Name: "c2", Image: "image2"},
				{Name: "c3", Image: "image3"},
			},
		},
		{
			Scenario: "Replace all containers",
			Existing: []corev1.Container{
				{Name: "c1", Image: "image1"},
				{Name: "c2", Image: "image2"},
			},
			Overrides: []corev1.Container{
				{Name: "c1", Image: "new-image1"},
				{Name: "c2", Image: "new-image2"},
			},

			ExpectedNames: []string{"c1", "c2"},
			Expected: []corev1.Container{
				{Name: "c1", Image: "new-image1"},
				{Name: "c2", Image: "new-image2"},
			},
		},
		{
			Scenario: "Multiple new containers",
			Existing: []corev1.Container{
				{Name: "c1", Image: "image1"},
			},
			Overrides: []corev1.Container{
				{Name: "c2", Image: "image2"},
				{Name: "c3", Image: "image3"},
			},

			ExpectedNames: []string{"c1", "c2", "c3"},
			Expected: []corev1.Container{
				{Name: "c1", Image: "image1"},
				{Name: "c2", Image: "image2"},
				{Name: "c3", Image: "image3"},
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.Scenario, func(t *testing.T) {
			result := applyContainerOverrides(tc.Existing, tc.Overrides, metal3api.ContainerOverrideModeReplace)

			var names []string
			for _, cont := range result {
				names = append(names, cont.Name)
			}

			assert.Equal(t, tc.ExpectedNames, names)
			assert.Equal(t, tc.Expected, result)
		})
	}
}

func TestApplyVolumeOverrides(t *testing.T) {
	testCases := []struct {
		Scenario string

		Existing  []corev1.Volume
		Overrides []corev1.Volume

		ExpectedNames []string
		Expected      []corev1.Volume
	}{
		{
			Scenario: "No overrides",
			Existing: []corev1.Volume{
				{Name: "v1"},
				{Name: "v2"},
			},
			Overrides: nil,

			ExpectedNames: []string{"v1", "v2"},
			Expected: []corev1.Volume{
				{Name: "v1"},
				{Name: "v2"},
			},
		},
		{
			Scenario: "Empty overrides",
			Existing: []corev1.Volume{
				{Name: "v1"},
			},
			Overrides: []corev1.Volume{},

			ExpectedNames: []string{"v1"},
			Expected: []corev1.Volume{
				{Name: "v1"},
			},
		},
		{
			Scenario: "Append new volume",
			Existing: []corev1.Volume{
				{Name: "v1"},
			},
			Overrides: []corev1.Volume{
				{
					Name: "extra",
					VolumeSource: corev1.VolumeSource{
						PersistentVolumeClaim: &corev1.PersistentVolumeClaimVolumeSource{ClaimName: "my-pvc"},
					},
				},
			},

			ExpectedNames: []string{"v1", "extra"},
			Expected: []corev1.Volume{
				{Name: "v1"},
				{
					Name: "extra",
					VolumeSource: corev1.VolumeSource{
						PersistentVolumeClaim: &corev1.PersistentVolumeClaimVolumeSource{ClaimName: "my-pvc"},
					},
				},
			},
		},
		{
			Scenario: "Replace existing volume by name",
			Existing: []corev1.Volume{
				{Name: "v1"},
				{
					Name:         "v2",
					VolumeSource: corev1.VolumeSource{EmptyDir: &corev1.EmptyDirVolumeSource{}},
				},
			},
			Overrides: []corev1.Volume{
				{
					Name: "v2",
					VolumeSource: corev1.VolumeSource{
						ConfigMap: &corev1.ConfigMapVolumeSource{
							LocalObjectReference: corev1.LocalObjectReference{Name: "my-cm"},
						},
					},
				},
			},

			ExpectedNames: []string{"v1", "v2"},
			Expected: []corev1.Volume{
				{Name: "v1"},
				{
					Name: "v2",
					VolumeSource: corev1.VolumeSource{
						ConfigMap: &corev1.ConfigMapVolumeSource{
							LocalObjectReference: corev1.LocalObjectReference{Name: "my-cm"},
						},
					},
				},
			},
		},
		{
			Scenario: "Replace and append",
			Existing: []corev1.Volume{
				{Name: "v1"},
				{Name: "v2"},
			},
			Overrides: []corev1.Volume{
				{
					Name:         "v1",
					VolumeSource: corev1.VolumeSource{EmptyDir: &corev1.EmptyDirVolumeSource{}},
				},
				{Name: "v3"},
			},

			ExpectedNames: []string{"v1", "v2", "v3"},
			Expected: []corev1.Volume{
				{
					Name:         "v1",
					VolumeSource: corev1.VolumeSource{EmptyDir: &corev1.EmptyDirVolumeSource{}},
				},
				{Name: "v2"},
				{Name: "v3"},
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.Scenario, func(t *testing.T) {
			result := applyVolumeOverrides(tc.Existing, tc.Overrides)

			var names []string
			for _, vol := range result {
				names = append(names, vol.Name)
			}

			assert.Equal(t, tc.ExpectedNames, names)
			assert.Equal(t, tc.Expected, result)
		})
	}
}

func TestApplyOverridesToPodVolumes(t *testing.T) {
	initial := corev1.PodTemplateSpec{
		Spec: corev1.PodSpec{
			Volumes: []corev1.Volume{
				{Name: "ironic-shared"},
			},
		},
	}

	testCases := []struct {
		Scenario string

		Overrides *metal3api.Overrides

		ExpectedVolumes []string
	}{
		{
			Scenario:        "No overrides",
			ExpectedVolumes: []string{"ironic-shared"},
		},
		{
			Scenario:        "Empty overrides",
			Overrides:       &metal3api.Overrides{},
			ExpectedVolumes: []string{"ironic-shared"},
		},
		{
			Scenario: "Append volume",
			Overrides: &metal3api.Overrides{
				Volumes: []corev1.Volume{
					{
						Name: "extra",
						VolumeSource: corev1.VolumeSource{
							PersistentVolumeClaim: &corev1.PersistentVolumeClaimVolumeSource{ClaimName: "my-pvc"},
						},
					},
				},
			},
			ExpectedVolumes: []string{"ironic-shared", "extra"},
		},
		{
			Scenario: "Replace built-in volume",
			Overrides: &metal3api.Overrides{
				Volumes: []corev1.Volume{
					{
						Name: "ironic-shared",
						VolumeSource: corev1.VolumeSource{
							PersistentVolumeClaim: &corev1.PersistentVolumeClaimVolumeSource{ClaimName: "my-pvc"},
						},
					},
				},
			},
			ExpectedVolumes: []string{"ironic-shared"},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.Scenario, func(t *testing.T) {
			result := applyOverridesToPod(tc.Overrides, *initial.DeepCopy())

			var volumeNames []string
			for _, vol := range result.Spec.Volumes {
				volumeNames = append(volumeNames, vol.Name)
			}

			assert.Equal(t, tc.ExpectedVolumes, volumeNames)
		})
	}
}

func TestApplyOverridesToPod(t *testing.T) {
	initial := corev1.PodTemplateSpec{
		ObjectMeta: metav1.ObjectMeta{
			Labels: map[string]string{"key1": "value1"},
		},
		Spec: corev1.PodSpec{
			Containers: []corev1.Container{
				{
					Name: "c1",
					Env: []corev1.EnvVar{
						{
							Name:  "env1",
							Value: "value1",
						},
					},
				},
				{Name: "c2"},
			},
			InitContainers: []corev1.Container{
				{Name: "init1", Image: "init-image1"},
			},
		},
	}

	initialEnvs := map[string][]corev1.EnvVar{
		"c1": {
			{
				Name:  "env1",
				Value: "value1",
			},
		},
		"c2": nil,
	}

	testCases := []struct {
		Scenario string

		Overrides *metal3api.Overrides

		ExpectedAnnotations    map[string]string
		ExpectedLabels         map[string]string
		ExpectedContainers     []string
		ExpectedInitContainers []string
		ExpectedEnvs           map[string][]corev1.EnvVar
	}{
		{
			Scenario: "No overrides",

			ExpectedLabels:         map[string]string{"key1": "value1"},
			ExpectedContainers:     []string{"c1", "c2"},
			ExpectedInitContainers: []string{"init1"},
			ExpectedEnvs:           initialEnvs,
		},
		{
			Scenario:  "Empty overrides",
			Overrides: &metal3api.Overrides{},

			ExpectedLabels:         map[string]string{"key1": "value1"},
			ExpectedContainers:     []string{"c1", "c2"},
			ExpectedInitContainers: []string{"init1"},
			ExpectedEnvs:           initialEnvs,
		},
		{
			Scenario: "Keep builtin labels",
			Overrides: &metal3api.Overrides{
				Labels: map[string]string{"key1": "no value"},
			},

			ExpectedLabels:         map[string]string{"key1": "value1"},
			ExpectedContainers:     []string{"c1", "c2"},
			ExpectedInitContainers: []string{"init1"},
			ExpectedEnvs:           initialEnvs,
		},
		{
			Scenario: "New labels and annotations",
			Overrides: &metal3api.Overrides{
				Annotations: map[string]string{"key2": "value2"},
				Labels:      map[string]string{"key3": "value3"},
			},

			ExpectedAnnotations:    map[string]string{"key2": "value2"},
			ExpectedLabels:         map[string]string{"key1": "value1", "key3": "value3"},
			ExpectedContainers:     []string{"c1", "c2"},
			ExpectedInitContainers: []string{"init1"},
			ExpectedEnvs:           initialEnvs,
		},
		{
			Scenario: "Replace container",
			Overrides: &metal3api.Overrides{
				Containers: []corev1.Container{
					{
						Name: "c2",
						Env: []corev1.EnvVar{
							{Name: "new-env", Value: "new-value"},
						},
					},
				},
			},

			ExpectedLabels:         map[string]string{"key1": "value1"},
			ExpectedContainers:     []string{"c1", "c2"},
			ExpectedInitContainers: []string{"init1"},
			ExpectedEnvs: map[string][]corev1.EnvVar{
				"c1": {
					{
						Name:  "env1",
						Value: "value1",
					},
				},
				"c2": {
					{Name: "new-env", Value: "new-value"},
				},
			},
		},
		{
			Scenario: "Add new container",
			Overrides: &metal3api.Overrides{
				Containers: []corev1.Container{
					{Name: "c3", Image: "image3"},
				},
			},

			ExpectedLabels:         map[string]string{"key1": "value1"},
			ExpectedContainers:     []string{"c1", "c2", "c3"},
			ExpectedInitContainers: []string{"init1"},
			ExpectedEnvs: map[string][]corev1.EnvVar{
				"c1": {
					{
						Name:  "env1",
						Value: "value1",
					},
				},
				"c2": nil,
				"c3": nil,
			},
		},
		{
			Scenario: "Replace init container",
			Overrides: &metal3api.Overrides{
				InitContainers: []corev1.Container{
					{Name: "init1", Image: "new-init-image1"},
				},
			},

			ExpectedLabels:         map[string]string{"key1": "value1"},
			ExpectedContainers:     []string{"c1", "c2"},
			ExpectedInitContainers: []string{"init1"},
			ExpectedEnvs:           initialEnvs,
		},
		{
			Scenario: "Add new init container",
			Overrides: &metal3api.Overrides{
				InitContainers: []corev1.Container{
					{Name: "init2", Image: "init-image2"},
				},
			},

			ExpectedLabels:         map[string]string{"key1": "value1"},
			ExpectedContainers:     []string{"c1", "c2"},
			ExpectedInitContainers: []string{"init1", "init2"},
			ExpectedEnvs:           initialEnvs,
		},
		{
			Scenario: "Full override with containers and init containers",
			Overrides: &metal3api.Overrides{
				Annotations: map[string]string{"anno1": "val1"},
				Labels:      map[string]string{"label1": "val1"},
				Containers: []corev1.Container{
					{Name: "c1", Image: "new-c1"},
					{Name: "c3", Image: "c3"},
				},
				InitContainers: []corev1.Container{
					{Name: "init1", Image: "new-init1"},
					{Name: "init2", Image: "init2"},
				},
			},

			ExpectedAnnotations:    map[string]string{"anno1": "val1"},
			ExpectedLabels:         map[string]string{"key1": "value1", "label1": "val1"},
			ExpectedContainers:     []string{"c1", "c2", "c3"},
			ExpectedInitContainers: []string{"init1", "init2"},
			ExpectedEnvs: map[string][]corev1.EnvVar{
				"c1": nil,
				"c2": nil,
				"c3": nil,
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.Scenario, func(t *testing.T) {
			result := applyOverridesToPod(tc.Overrides, *initial.DeepCopy())

			var containerNames []string
			envs := make(map[string][]corev1.EnvVar)

			for _, cont := range result.Spec.Containers {
				containerNames = append(containerNames, cont.Name)
				envs[cont.Name] = cont.Env
			}

			var initContainerNames []string
			for _, cont := range result.Spec.InitContainers {
				initContainerNames = append(initContainerNames, cont.Name)
			}

			assert.Equal(t, tc.ExpectedContainers, containerNames)
			assert.Equal(t, tc.ExpectedInitContainers, initContainerNames)
			assert.Equal(t, tc.ExpectedAnnotations, result.Annotations)
			assert.Equal(t, tc.ExpectedLabels, result.Labels)
			assert.Equal(t, tc.ExpectedEnvs, envs)
		})
	}
}

func TestMergeContainersPreservesServerDefaults(t *testing.T) {
	// Simulate a server-returned container with defaults filled in
	target := []corev1.Container{{
		Name:                     "ironic",
		Image:                    "old-image",
		Command:                  []string{"/bin/old"},
		TerminationMessagePath:   "/dev/termination-log",
		TerminationMessagePolicy: corev1.TerminationMessageReadFile,
		ImagePullPolicy:          corev1.PullIfNotPresent,
		ReadinessProbe: &corev1.Probe{
			ProbeHandler: corev1.ProbeHandler{
				HTTPGet: &corev1.HTTPGetAction{
					Path:   "/",
					Scheme: corev1.URISchemeHTTP,
					Port:   intstr.FromInt(42),
				},
			},
		},
	}}

	source := []corev1.Container{{
		Name:       "ironic",
		Image:      "new-image",
		Command:    []string{"/bin/new"},
		Env:        []corev1.EnvVar{{Name: "FOO", Value: "bar"}},
		WorkingDir: "/workhere",
		ReadinessProbe: &corev1.Probe{
			ProbeHandler: corev1.ProbeHandler{
				HTTPGet: &corev1.HTTPGetAction{
					Port: intstr.FromInt(42),
				},
			},
		},
	}}

	result := mergeContainers(target, source)

	// Operator-set fields must update
	assert.Equal(t, "new-image", result[0].Image)
	assert.Equal(t, []string{"/bin/new"}, result[0].Command)
	assert.Equal(t, []corev1.EnvVar{{Name: "FOO", Value: "bar"}}, result[0].Env)
	assert.Equal(t, "/workhere", result[0].WorkingDir)
	assert.Equal(t, int32(42), result[0].ReadinessProbe.HTTPGet.Port.IntVal)

	// Server-defaulted fields must be preserved
	assert.Equal(t, "/dev/termination-log", result[0].TerminationMessagePath)
	assert.Equal(t, corev1.TerminationMessageReadFile, result[0].TerminationMessagePolicy)
	assert.Equal(t, corev1.PullIfNotPresent, result[0].ImagePullPolicy)
	assert.Equal(t, corev1.URISchemeHTTP, result[0].ReadinessProbe.HTTPGet.Scheme)
	assert.Equal(t, "/", result[0].ReadinessProbe.HTTPGet.Path)

	// Idempotency: repeated calls don't change the result
	expected := []corev1.Container{*result[0].DeepCopy()}
	result2 := mergeContainers(result, result)
	assert.Truef(t, equality.Semantic.DeepEqual(expected, result2),
		"mergeContainers must be idempotent: %v != %v", expected, result2)
}

func TestMergeContainersIdempotent(t *testing.T) {
	// Simulate a server-returned container with all known defaults
	target := []corev1.Container{{
		Name:                     "ironic",
		Image:                    "image",
		Env:                      []corev1.EnvVar{{Name: "FOO", Value: "bar"}},
		TerminationMessagePath:   "/dev/termination-log",
		TerminationMessagePolicy: corev1.TerminationMessageReadFile,
		ImagePullPolicy:          corev1.PullIfNotPresent,
		LivenessProbe: &corev1.Probe{
			ProbeHandler: corev1.ProbeHandler{
				Exec: &corev1.ExecAction{Command: []string{"true"}},
			},
			InitialDelaySeconds: probeInitialDelay,
			TimeoutSeconds:      probeTimeout,
			PeriodSeconds:       10,
			SuccessThreshold:    1,
			FailureThreshold:    probeFailureThreshold,
		},
	}}
	expected := []corev1.Container{*target[0].DeepCopy()}

	source := []corev1.Container{{
		Name:  "ironic",
		Image: "image",
		Env:   []corev1.EnvVar{{Name: "FOO", Value: "bar"}},
		LivenessProbe: newProbe(corev1.ProbeHandler{
			Exec: &corev1.ExecAction{Command: []string{"true"}},
		}),
	}}

	// Idempotency: applying previously applied values doesn't change the result
	result := mergeContainers(target, source)
	assert.Truef(t, equality.Semantic.DeepEqual(expected, result),
		"mergeContainers must be idempotent: %v != %v", expected, result)
}

func TestMergeContainersOverrideDefaultedFields(t *testing.T) {
	target := []corev1.Container{{
		Name:                     "ironic",
		Image:                    "old-image",
		TerminationMessagePath:   "/dev/termination-log",
		TerminationMessagePolicy: corev1.TerminationMessageReadFile,
		ImagePullPolicy:          corev1.PullIfNotPresent,
		LivenessProbe: &corev1.Probe{
			ProbeHandler: corev1.ProbeHandler{
				Exec: &corev1.ExecAction{Command: []string{"true"}},
			},
			InitialDelaySeconds: probeInitialDelay,
			TimeoutSeconds:      probeTimeout,
			PeriodSeconds:       10,
			SuccessThreshold:    1,
			FailureThreshold:    probeFailureThreshold,
		},
	}}

	source := []corev1.Container{{
		Name:            "ironic",
		Image:           "new-image",
		ImagePullPolicy: corev1.PullAlways,
		LivenessProbe: &corev1.Probe{
			ProbeHandler: corev1.ProbeHandler{
				Exec: &corev1.ExecAction{Command: []string{"true"}},
			},
			TimeoutSeconds: 42,
		},
	}}
	expectedProbe := &corev1.Probe{
		ProbeHandler: corev1.ProbeHandler{
			Exec: &corev1.ExecAction{Command: []string{"true"}},
		},
		InitialDelaySeconds: probeInitialDelay,
		TimeoutSeconds:      42,
		PeriodSeconds:       10,
		SuccessThreshold:    1,
		FailureThreshold:    probeFailureThreshold,
	}

	result := mergeContainers(target, source)

	// User-specified override must win over the server default
	assert.Equal(t, corev1.PullAlways, result[0].ImagePullPolicy)
	assert.Truef(t, equality.Semantic.DeepEqual(result[0].LivenessProbe, expectedProbe),
		"probes must match after mergeContainers: %v != %v", result[0].LivenessProbe, expectedProbe)
	// Other server defaults still preserved
	assert.Equal(t, "/dev/termination-log", result[0].TerminationMessagePath)
	assert.Equal(t, corev1.TerminationMessageReadFile, result[0].TerminationMessagePolicy)
}

func TestMergeContainersDifferentLengths(t *testing.T) {
	target := []corev1.Container{
		{Name: "ironic", Image: "old"},
		{Name: "httpd", Image: "old"},
	}

	source := []corev1.Container{
		{Name: "ironic", Image: "new"},
		{Name: "httpd", Image: "new"},
		{Name: "dnsmasq", Image: "new"},
	}

	result := mergeContainers(target, source)

	assert.Len(t, result, 3)
	assert.Equal(t, "ironic", result[0].Name)
	assert.Equal(t, "dnsmasq", result[2].Name)
}

func TestMergePodTemplatesTolerations(t *testing.T) {
	toleration := corev1.Toleration{
		Key:      "node-role.kubernetes.io/control-plane",
		Operator: corev1.TolerationOpExists,
		Effect:   corev1.TaintEffectNoSchedule,
	}

	t.Run("adds tolerations", func(t *testing.T) {
		target := corev1.PodTemplateSpec{}
		source := corev1.PodTemplateSpec{
			Spec: corev1.PodSpec{Tolerations: []corev1.Toleration{toleration}},
		}

		mergePodTemplates(&target, source)

		assert.Equal(t, []corev1.Toleration{toleration}, target.Spec.Tolerations)
	})

	t.Run("clears tolerations that are no longer configured", func(t *testing.T) {
		target := corev1.PodTemplateSpec{
			Spec: corev1.PodSpec{Tolerations: []corev1.Toleration{toleration}},
		}
		source := corev1.PodTemplateSpec{}

		mergePodTemplates(&target, source)

		assert.Nil(t, target.Spec.Tolerations)
	})
}

func TestApplyOverridesToPodTolerations(t *testing.T) {
	initial := corev1.PodTemplateSpec{}

	testCases := []struct {
		Scenario string

		Overrides *metal3api.Overrides

		ExpectedTolerations []corev1.Toleration
	}{
		{
			Scenario: "No overrides",
		},
		{
			Scenario:  "Empty overrides",
			Overrides: &metal3api.Overrides{},
		},
		{
			Scenario: "Add tolerations",
			Overrides: &metal3api.Overrides{
				Tolerations: []corev1.Toleration{
					{
						Key:      "node-role.kubernetes.io/control-plane",
						Operator: corev1.TolerationOpExists,
						Effect:   corev1.TaintEffectNoSchedule,
					},
				},
			},
			ExpectedTolerations: []corev1.Toleration{
				{
					Key:      "node-role.kubernetes.io/control-plane",
					Operator: corev1.TolerationOpExists,
					Effect:   corev1.TaintEffectNoSchedule,
				},
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.Scenario, func(t *testing.T) {
			result := applyOverridesToPod(tc.Overrides, *initial.DeepCopy())

			assert.Equal(t, tc.ExpectedTolerations, result.Spec.Tolerations)
		})
	}
}

func TestContainerOverridesMerge(t *testing.T) {
	existing := []corev1.Container{
		{
			Name:    "ironic",
			Image:   "ironic:v1",
			Command: []string{"/bin/runironic"},
			Env: []corev1.EnvVar{
				{Name: "A", Value: "1"},
				{Name: "B", Value: "2"},
			},
			VolumeMounts: []corev1.VolumeMount{
				{Name: "config", MountPath: "/etc/ironic"},
			},
			Ports: []corev1.ContainerPort{
				{Name: "api", ContainerPort: 6385},
			},
			SecurityContext: &corev1.SecurityContext{RunAsUser: ptr.To(int64(997))},
			LivenessProbe:   &corev1.Probe{TimeoutSeconds: 10},
		},
		{Name: "httpd", Image: "httpd:v1"},
	}

	overrides := []corev1.Container{
		{
			Name:  "ironic",
			Image: "downstream/ironic:v2",
			Env: []corev1.EnvVar{
				{Name: "B", Value: "20"},
				{Name: "C", Value: "3"},
			},
			VolumeMounts: []corev1.VolumeMount{
				{Name: "downstream-config", MountPath: "/etc/downstream/config"},
			},
			Ports: []corev1.ContainerPort{
				{ContainerPort: 9999},
			},
		},
		{Name: "extra", Image: "extra:v1"},
	}

	result := applyContainerOverrides(existing, overrides, metal3api.ContainerOverrideModeMerge)

	assert.Equal(t, []corev1.Container{
		{
			Name:    "ironic",
			Image:   "downstream/ironic:v2",
			Command: []string{"/bin/runironic"},
			Env: []corev1.EnvVar{
				{Name: "A", Value: "1"},
				{Name: "B", Value: "20"},
				{Name: "C", Value: "3"},
			},
			VolumeMounts: []corev1.VolumeMount{
				{Name: "config", MountPath: "/etc/ironic"},
				{Name: "downstream-config", MountPath: "/etc/downstream/config"},
			},
			Ports: []corev1.ContainerPort{
				{Name: "api", ContainerPort: 6385},
				{ContainerPort: 9999},
			},
			SecurityContext: &corev1.SecurityContext{RunAsUser: ptr.To(int64(997))},
			LivenessProbe:   &corev1.Probe{TimeoutSeconds: 10},
		},
		{Name: "httpd", Image: "httpd:v1"},
		{Name: "extra", Image: "extra:v1"},
	}, result)

	// The existing containers are not modified.
	assert.Equal(t, "ironic:v1", existing[0].Image)
	assert.Len(t, existing[0].Env, 2)
}

func TestContainerOverridesMergeReplacesDuplicateEnv(t *testing.T) {
	// buildIronicEnvVars can emit the same variable twice (extraConfig and the
	// Prometheus exporter), and Kubernetes uses the last one.
	existing := []corev1.Container{{
		Name: "ironic",
		Env: []corev1.EnvVar{
			{Name: "OS_SENSOR_DATA__INTERVAL", Value: "60"},
			{Name: "A", Value: "1"},
			{Name: "OS_SENSOR_DATA__INTERVAL", Value: "120"},
		},
	}}
	overrides := []corev1.Container{{
		Name: "ironic",
		Env: []corev1.EnvVar{
			{Name: "OS_SENSOR_DATA__INTERVAL", Value: "30"},
		},
	}}

	result := applyContainerOverrides(existing, overrides, metal3api.ContainerOverrideModeMerge)

	assert.Equal(t, []corev1.EnvVar{
		{Name: "OS_SENSOR_DATA__INTERVAL", Value: "30"},
		{Name: "A", Value: "1"},
		{Name: "OS_SENSOR_DATA__INTERVAL", Value: "30"},
	}, result[0].Env)
}

func TestContainerOverridesMergeReplacesPointerFields(t *testing.T) {
	existing := []corev1.Container{{
		Name:            "ironic",
		SecurityContext: &corev1.SecurityContext{RunAsUser: ptr.To(int64(997))},
		ReadinessProbe:  &corev1.Probe{TimeoutSeconds: 10},
	}}
	overrides := []corev1.Container{{
		Name:            "ironic",
		SecurityContext: &corev1.SecurityContext{},
		ReadinessProbe:  &corev1.Probe{TimeoutSeconds: 30},
	}}

	result := applyContainerOverrides(existing, overrides, metal3api.ContainerOverrideModeMerge)

	assert.Equal(t, &corev1.SecurityContext{}, result[0].SecurityContext)
	assert.Equal(t, int32(30), result[0].ReadinessProbe.TimeoutSeconds)
}

func TestApplyOverridesToPodMergeMode(t *testing.T) {
	podTemplate := corev1.PodTemplateSpec{
		Spec: corev1.PodSpec{
			Containers: []corev1.Container{{
				Name:         "ironic",
				Image:        "ironic:v1",
				VolumeMounts: []corev1.VolumeMount{{Name: "config", MountPath: "/etc/ironic"}},
			}},
		},
	}
	overrides := &metal3api.Overrides{
		ContainerOverrideMode: metal3api.ContainerOverrideModeMerge,
		Containers: []corev1.Container{{
			Name:         "ironic",
			VolumeMounts: []corev1.VolumeMount{{Name: "downstream-config", MountPath: "/etc/downstream/config"}},
		}},
		Volumes: []corev1.Volume{{Name: "downstream-config"}},
	}

	result := applyOverridesToPod(overrides, podTemplate)

	assert.Equal(t, "ironic:v1", result.Spec.Containers[0].Image)
	assert.Equal(t, []corev1.VolumeMount{
		{Name: "config", MountPath: "/etc/ironic"},
		{Name: "downstream-config", MountPath: "/etc/downstream/config"},
	}, result.Spec.Containers[0].VolumeMounts)
	assert.Equal(t, []corev1.Volume{{Name: "downstream-config"}}, result.Spec.Volumes)
}

func TestContainerOverridesMergeVolumeMountsByPath(t *testing.T) {
	existing := []corev1.Container{{
		Name: "ironic",
		VolumeMounts: []corev1.VolumeMount{
			{Name: "ironic-data", MountPath: "/data"},
			{Name: "ironic-data", MountPath: "/conf"},
			{Name: "cert-ironic", MountPath: "/certs/ironic", ReadOnly: true},
		},
	}}
	overrides := []corev1.Container{{
		Name: "ironic",
		VolumeMounts: []corev1.VolumeMount{
			// same path: replaces that mount only
			{Name: "ironic-data", MountPath: "/conf", ReadOnly: true},
			// same volume at a new path: added next to the existing mount
			{Name: "cert-ironic", MountPath: "/certs/extra", ReadOnly: true},
		},
	}}

	result := applyContainerOverrides(existing, overrides, metal3api.ContainerOverrideModeMerge)

	assert.Equal(t, []corev1.VolumeMount{
		{Name: "ironic-data", MountPath: "/data"},
		{Name: "ironic-data", MountPath: "/conf", ReadOnly: true},
		{Name: "cert-ironic", MountPath: "/certs/ironic", ReadOnly: true},
		{Name: "cert-ironic", MountPath: "/certs/extra", ReadOnly: true},
	}, result[0].VolumeMounts)
}

func TestContainerOverridesMergeCarriesRemainingFields(t *testing.T) {
	always := corev1.ContainerRestartPolicyAlways
	existing := []corev1.Container{{
		Name:          "ironic",
		VolumeDevices: []corev1.VolumeDevice{{Name: "disk", DevicePath: "/dev/xvda"}},
	}}
	override := corev1.Container{
		Name:                   "ironic",
		TerminationMessagePath: "/tmp/termination-log",
		RestartPolicy:          &always,
		RestartPolicyRules: []corev1.ContainerRestartRule{{
			Action: corev1.ContainerRestartRuleActionRestart,
			ExitCodes: &corev1.ContainerRestartRuleOnExitCodes{
				Operator: corev1.ContainerRestartRuleOnExitCodesOpIn,
				Values:   []int32{42},
			},
		}},
		ResizePolicy: []corev1.ContainerResizePolicy{{
			ResourceName:  corev1.ResourceCPU,
			RestartPolicy: corev1.NotRequired,
		}},
		VolumeDevices: []corev1.VolumeDevice{{Name: "extra-disk", DevicePath: "/dev/xvdb"}},
		Stdin:         true,
		StdinOnce:     true,
		TTY:           true,
	}

	result := applyContainerOverrides(existing, []corev1.Container{override}, metal3api.ContainerOverrideModeMerge)[0]

	assert.Equal(t, override.TerminationMessagePath, result.TerminationMessagePath)
	assert.Equal(t, override.RestartPolicy, result.RestartPolicy)
	assert.Equal(t, override.RestartPolicyRules, result.RestartPolicyRules)
	assert.Equal(t, override.ResizePolicy, result.ResizePolicy)
	assert.Equal(t, []corev1.VolumeDevice{
		{Name: "disk", DevicePath: "/dev/xvda"},
		{Name: "extra-disk", DevicePath: "/dev/xvdb"},
	}, result.VolumeDevices)
	assert.True(t, result.Stdin)
	assert.True(t, result.StdinOnce)
	assert.True(t, result.TTY)
}

func TestApplyOverridesToJobPodSkipsContainers(t *testing.T) {
	toleration := corev1.Toleration{Key: "dedicated", Operator: corev1.TolerationOpExists}
	podTemplate := corev1.PodTemplateSpec{
		Spec: corev1.PodSpec{
			Containers: []corev1.Container{{Name: "database-upgrade", Image: "ironic:v1"}},
		},
	}

	for _, mode := range []metal3api.ContainerOverrideMode{metal3api.ContainerOverrideModeReplace, metal3api.ContainerOverrideModeMerge} {
		t.Run(string(mode), func(t *testing.T) {
			overrides := &metal3api.Overrides{
				ContainerOverrideMode: mode,
				Containers: []corev1.Container{
					{Name: "ironic", VolumeMounts: []corev1.VolumeMount{{Name: "extra", MountPath: "/extra"}}},
					{Name: "sidecar", Image: "sidecar:v1"},
				},
				InitContainers: []corev1.Container{{Name: "init", Image: "init:v1"}},
				Tolerations:    []corev1.Toleration{toleration},
				Labels:         map[string]string{"team": "metal3"},
			}

			result := applyOverridesToJobPod(overrides, *podTemplate.DeepCopy())

			assert.Equal(t, []corev1.Container{{Name: "database-upgrade", Image: "ironic:v1"}}, result.Spec.Containers)
			assert.Empty(t, result.Spec.InitContainers)
			assert.Equal(t, []corev1.Toleration{toleration}, result.Spec.Tolerations)
			assert.Equal(t, "metal3", result.Labels["team"])
			// the overrides themselves are left alone for the main pod
			assert.Len(t, overrides.Containers, 2)
		})
	}
}
