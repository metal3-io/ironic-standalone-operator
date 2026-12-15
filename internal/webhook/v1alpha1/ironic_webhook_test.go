/*
Copyright 2026.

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
	"testing"

	"github.com/stretchr/testify/require"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	metal3api "github.com/metal3-io/ironic-standalone-operator/api/v1alpha1"
)

func TestValidateRetiredVersionFinalizerRemoval(t *testing.T) {
	validator := &IronicCustomValidator{}
	deletedAt := metav1.Now()
	old := &metal3api.Ironic{
		ObjectMeta: metav1.ObjectMeta{
			Name:              "retired-ironic",
			Namespace:         "default",
			Finalizers:        []string{"ironic.metal3.io"},
			DeletionTimestamp: &deletedAt,
		},
		Spec: metal3api.IronicSpec{Version: "37.0"},
	}

	t.Run("finalizer removal", func(t *testing.T) {
		updated := old.DeepCopy()
		updated.Finalizers = nil
		_, err := validator.ValidateUpdate(t.Context(), old, updated)
		require.NoError(t, err)
	})

	t.Run("finalizer removal with a spec change", func(t *testing.T) {
		updated := old.DeepCopy()
		updated.Finalizers = nil
		updated.Spec.DeployRamdisk.ExtraKernelParams = "console=ttyS0"
		_, err := validator.ValidateUpdate(t.Context(), old, updated)
		require.ErrorContains(t, err, "version 37.0 is not supported")
	})

	t.Run("change to a retired version", func(t *testing.T) {
		supported := old.DeepCopy()
		supported.Spec.Version = "40.0"
		_, err := validator.ValidateUpdate(t.Context(), supported, old)
		require.ErrorContains(t, err, "version 37.0 is not supported")
	})

	t.Run("create", func(t *testing.T) {
		created := &metal3api.Ironic{Spec: old.Spec}
		_, err := validator.ValidateCreate(t.Context(), created)
		require.ErrorContains(t, err, "version 37.0 is not supported")
	})
}
