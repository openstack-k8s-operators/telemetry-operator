package controller

import (
	"context"
	"errors"
	"testing"

	"github.com/onsi/gomega"
	keystonev1 "github.com/openstack-k8s-operators/keystone-operator/api/v1beta1"
	condition "github.com/openstack-k8s-operators/lib-common/modules/common/condition"
	"github.com/openstack-k8s-operators/telemetry-operator/internal/metricstorage"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
)

// TestCheckAetosReady verifies that Aodh is only configured once the Aetos
// KeystoneEndpoint is ready: Aodh has no direct Prometheus configuration to
// fall back to.
func TestCheckAetosReady(t *testing.T) {
	const ns = "openstack"

	endpoint := func(status corev1.ConditionStatus) *keystonev1.KeystoneEndpoint {
		ep := &keystonev1.KeystoneEndpoint{
			ObjectMeta: metav1.ObjectMeta{Name: metricstorage.AetosServiceName, Namespace: ns},
		}
		ep.Status.Conditions = condition.Conditions{{
			Type:   condition.ReadyCondition,
			Status: status,
		}}
		return ep
	}

	cases := map[string]struct {
		objs    []*keystonev1.KeystoneEndpoint
		wantErr string
	}{
		"Aetos endpoint missing": {
			wantErr: "not found",
		},
		"Aetos endpoint not ready": {
			objs:    []*keystonev1.KeystoneEndpoint{endpoint(corev1.ConditionFalse)},
			wantErr: "is not ready",
		},
		"Aetos endpoint ready": {
			objs: []*keystonev1.KeystoneEndpoint{endpoint(corev1.ConditionTrue)},
		},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			g := gomega.NewWithT(t)
			scheme := runtime.NewScheme()
			g.Expect(keystonev1.AddToScheme(scheme)).To(gomega.Succeed())
			builder := fake.NewClientBuilder().WithScheme(scheme)
			for _, o := range tc.objs {
				builder = builder.WithObjects(o).WithStatusSubresource(o)
			}
			r := &AutoscalingReconciler{Client: builder.Build(), Scheme: scheme}
			// the fake client drops status on create, so set it explicitly
			for _, o := range tc.objs {
				g.Expect(r.Status().Update(context.Background(), o)).To(gomega.Succeed())
			}

			err := r.checkAetosReady(context.Background(), ns)
			if tc.wantErr == "" {
				g.Expect(err).ToNot(gomega.HaveOccurred())
				return
			}
			g.Expect(err).To(gomega.HaveOccurred())
			g.Expect(errors.Is(err, ErrAetosNotReady)).To(gomega.BeTrue())
			g.Expect(err.Error()).To(gomega.ContainSubstring(tc.wantErr))
		})
	}
}
