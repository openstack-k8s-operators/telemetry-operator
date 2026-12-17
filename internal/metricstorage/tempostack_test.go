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

package metricstorage

import (
	"errors"
	"testing"
	"time"

	telemetryv1 "github.com/openstack-k8s-operators/telemetry-operator/api/v1beta1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

func newTracingMetricStorage() *telemetryv1.MetricStorage {
	return &telemetryv1.MetricStorage{
		ObjectMeta: metav1.ObjectMeta{Name: "metric-storage", Namespace: "openstack"},
		Spec: telemetryv1.MetricStorageSpec{
			MetricStorageSpecBase: telemetryv1.MetricStorageSpecBase{
				TracingStack: &telemetryv1.TracingStack{
					Storage: telemetryv1.TracingObjectStorageSpec{
						Secret: telemetryv1.ObjectStorageSecretSpec{Name: "tracing-tempo-s3", Type: "s3"},
					},
					StorageSize:        resource.MustParse("10Gi"),
					Retention:          metav1.Duration{Duration: 48 * time.Hour},
					JaegerQueryEnabled: true,
				},
			},
		},
	}
}

func TestTempoStackSpec(t *testing.T) {
	instance := newTracingMetricStorage()
	instance.Spec.TracingStack.NodeSelector = &map[string]string{"role": "infra"}

	spec, err := TempoStackSpec(instance)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	u := &unstructured.Unstructured{Object: map[string]any{"spec": spec}}

	checks := map[string][]string{
		"tracing-tempo-s3": {"spec", "storage", "secret", "name"},
		"s3":               {"spec", "storage", "secret", "type"},
		"10Gi":             {"spec", "storageSize"},
		"48h0m0s":          {"spec", "retention", "global", "traces"},
		"infra":            {"spec", "template", "ingester", "nodeSelector", "role"},
	}
	for want, path := range checks {
		got, found, err := unstructured.NestedString(u.Object, path...)
		if err != nil || !found || got != want {
			t.Errorf("%v: got %q (found=%v, err=%v), want %q", path, got, found, err, want)
		}
	}
	enabled, _, _ := unstructured.NestedBool(u.Object, "spec", "template", "queryFrontend", "jaegerQuery", "enabled")
	if !enabled {
		t.Errorf("jaegerQuery should be enabled")
	}
	if _, found, _ := unstructured.NestedMap(u.Object, "spec", "storage", "tls"); found {
		t.Errorf("tls should not be set")
	}
}

func TestTempoStackSpecNilTracingStack(t *testing.T) {
	instance := newTracingMetricStorage()
	instance.Spec.TracingStack = nil
	if _, err := TempoStackSpec(instance); err == nil {
		t.Errorf("expected error for nil tracingStack")
	}
}

func TestTempoStackSpecValidation(t *testing.T) {
	cases := map[string]struct {
		mutate func(*telemetryv1.TracingStack)
		want   error
	}{
		"missing name": {func(ts *telemetryv1.TracingStack) { ts.Storage.Secret.Name = "" }, ErrTracingSecretNameRequired},
		"missing type": {func(ts *telemetryv1.TracingStack) { ts.Storage.Secret.Type = "" }, ErrTracingSecretTypeRequired},
		"invalid type": {func(ts *telemetryv1.TracingStack) { ts.Storage.Secret.Type = "swift" }, ErrTracingInvalidSecretType},
		"missing ca": {func(ts *telemetryv1.TracingStack) {
			ts.Storage.TLS = &telemetryv1.ObjectStorageTLSSpec{}
		}, ErrTracingCANameRequired},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			instance := newTracingMetricStorage()
			tc.mutate(instance.Spec.TracingStack)
			if _, err := TempoStackSpec(instance); !errors.Is(err, tc.want) {
				t.Errorf("got %v, want %v", err, tc.want)
			}
		})
	}
}

func TestMergeTempoStackSpecPreservesDefaults(t *testing.T) {
	u := NewTempoStack(newTracingMetricStorage())
	u.Object["spec"] = map[string]any{
		"replicationFactor": int64(1),
		"storage":           map[string]any{"secret": map[string]any{"name": "old", "type": "s3"}},
	}
	MergeTempoStackSpec(u, map[string]any{
		"storage": map[string]any{"secret": map[string]any{"name": "new"}},
	})

	if name, _, _ := unstructured.NestedString(u.Object, "spec", "storage", "secret", "name"); name != "new" {
		t.Errorf("secret name not updated, got %q", name)
	}
	if typ, _, _ := unstructured.NestedString(u.Object, "spec", "storage", "secret", "type"); typ != "s3" {
		t.Errorf("secret type lost, got %q", typ)
	}
	if rf, _, _ := unstructured.NestedInt64(u.Object, "spec", "replicationFactor"); rf != 1 {
		t.Errorf("defaulted field lost")
	}
}

func TestIsTempoStackReady(t *testing.T) {
	u := NewTempoStack(newTracingMetricStorage())
	if ready, _ := IsTempoStackReady(u); ready {
		t.Errorf("TempoStack without status should not be ready")
	}
	u.Object["status"] = map[string]any{
		"conditions": []any{
			map[string]any{"type": "Ready", "status": "True", "message": "All components are operational"},
		},
	}
	if ready, msg := IsTempoStackReady(u); !ready || msg != "All components are operational" {
		t.Errorf("expected ready, got ready=%v msg=%q", ready, msg)
	}
}
