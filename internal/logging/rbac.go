/*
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

package logging

import (
	"context"
	"fmt"

	helper "github.com/openstack-k8s-operators/lib-common/modules/common/helper"
	telemetryv1 "github.com/openstack-k8s-operators/telemetry-operator/api/v1beta1"
	corev1 "k8s.io/api/core/v1"
	rbacv1 "k8s.io/api/rbac/v1"
	k8s_errors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// DeleteLegacyRbac removes the ServiceAccount, Role and RoleBinding that
// older operator versions created for every Logging CR. The Role granted
// "use" of the anyuid SCC, but no pod ever ran with that ServiceAccount, so
// the objects only widened the attack surface. They carry an owner reference
// to the Logging CR and would otherwise only be garbage collected when the CR
// is deleted, leaving the grant in place on upgraded deployments.
//
// Only objects controlled by this Logging instance are deleted, so that
// unrelated objects which happen to share the name are left untouched. The
// function is idempotent and safe to call on every reconcile.
func DeleteLegacyRbac(
	ctx context.Context,
	instance *telemetryv1.Logging,
	helper *helper.Helper,
) error {
	name := "telemetry-" + instance.Name

	// Delete the binding first so the grant goes away even if a later
	// deletion fails.
	objs := []client.Object{
		&rbacv1.RoleBinding{},
		&rbacv1.Role{},
		&corev1.ServiceAccount{},
	}
	names := []string{
		name + "-rolebinding",
		name + "-role",
		name,
	}

	for i, obj := range objs {
		key := types.NamespacedName{Name: names[i], Namespace: instance.Namespace}
		if err := deleteIfControlledBy(ctx, helper, instance, key, obj); err != nil {
			return err
		}
	}

	return nil
}

func deleteIfControlledBy(
	ctx context.Context,
	helper *helper.Helper,
	owner metav1.Object,
	key types.NamespacedName,
	obj client.Object,
) error {
	c := helper.GetClient()

	if err := c.Get(ctx, key, obj); err != nil {
		if k8s_errors.IsNotFound(err) {
			return nil
		}
		return err
	}

	if !metav1.IsControlledBy(obj, owner) {
		return nil
	}

	if err := c.Delete(ctx, obj); err != nil && !k8s_errors.IsNotFound(err) {
		return err
	}
	helper.GetLogger().Info(fmt.Sprintf("Deleted legacy %T %s", obj, key))

	return nil
}
