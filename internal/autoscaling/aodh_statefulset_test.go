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

package autoscaling

import (
	"strings"
	"testing"

	memcachedv1 "github.com/openstack-k8s-operators/infra-operator/apis/memcached/v1beta1"
	telemetryv1 "github.com/openstack-k8s-operators/telemetry-operator/api/v1beta1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// TestAodhEvaluatorHasNoDirectPrometheusConfig verifies that the evaluator can
// only reach Prometheus through Aetos (Keystone discovery): python-observabilityclient
// falls back to /etc/openstack/prometheus.yaml or PROMETHEUS_* env vars, so
// none of them may be present.
func TestAodhEvaluatorHasNoDirectPrometheusConfig(t *testing.T) {
	instance := &telemetryv1.Autoscaling{
		ObjectMeta: metav1.ObjectMeta{Name: "autoscaling", Namespace: "openstack"},
		Spec: telemetryv1.AutoscalingSpec{
			Aodh: telemetryv1.Aodh{EvaluatorImage: "aodh-evaluator"},
		},
	}

	sts, err := AodhStatefulSet(instance, "hash", map[string]string{}, nil, &memcachedv1.Memcached{}, nil)
	if err != nil {
		t.Fatalf("AodhStatefulSet returned error: %v", err)
	}

	for _, vol := range sts.Spec.Template.Spec.Volumes {
		if vol.Name == "custom-prometheus-ca" {
			t.Errorf("unexpected custom Prometheus CA volume %q", vol.Name)
		}
	}

	var evaluator *corev1.Container
	for i := range sts.Spec.Template.Spec.Containers {
		if sts.Spec.Template.Spec.Containers[i].Name == "aodh-evaluator" {
			evaluator = &sts.Spec.Template.Spec.Containers[i]
		}
	}
	if evaluator == nil {
		t.Fatal("aodh-evaluator container not found")
	}

	for _, vm := range evaluator.VolumeMounts {
		if strings.Contains(vm.MountPath, "prometheus") || strings.Contains(vm.SubPath, "prometheus") {
			t.Errorf("unexpected Prometheus mount on evaluator: %s (subPath %s)", vm.MountPath, vm.SubPath)
		}
	}
	for _, e := range evaluator.Env {
		if strings.HasPrefix(e.Name, "PROMETHEUS_") {
			t.Errorf("unexpected env var %s on evaluator", e.Name)
		}
	}
}
