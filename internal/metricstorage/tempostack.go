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
	"fmt"
	"slices"

	telemetryv1 "github.com/openstack-k8s-operators/telemetry-operator/api/v1beta1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
)

const (
	// TempoStackCRDName - name of the TempoStack CRD provided by the Tempo Operator
	TempoStackCRDName = "tempostacks.tempo.grafana.com"

	// TempoOTLPGRPCPort - OTLP gRPC port of the Tempo distributor
	TempoOTLPGRPCPort = 4317

	// TempoOTLPHTTPPort - OTLP HTTP port of the Tempo distributor
	TempoOTLPHTTPPort = 4318
)

// TempoStackGVK - GroupVersionKind of the TempoStack CR provided by the Tempo Operator.
// The TempoStack is handled as unstructured to avoid depending on the
// tempo-operator Go module.
var TempoStackGVK = schema.GroupVersionKind{
	Group:   "tempo.grafana.com",
	Version: "v1alpha1",
	Kind:    "TempoStack",
}

var (
	// ErrTracingSecretNameRequired is returned when the storage secret name is missing
	ErrTracingSecretNameRequired = errors.New("invalid MetricStorage spec. Field .spec.tracingStack.storage.secret.name is required")
	// ErrTracingSecretTypeRequired is returned when the storage secret type is missing
	ErrTracingSecretTypeRequired = errors.New("invalid MetricStorage spec. Field .spec.tracingStack.storage.secret.type is required")
	// ErrTracingInvalidSecretType is returned when the storage secret type is not valid
	ErrTracingInvalidSecretType = errors.New("invalid MetricStorage spec. Field .spec.tracingStack.storage.secret.type needs to be one of: s3, azure, gcs")
	// ErrTracingCANameRequired is returned when the TLS CA name is missing
	ErrTracingCANameRequired = errors.New("invalid MetricStorage spec. Field .spec.tracingStack.storage.tls.caName is required")
	// ErrTracingStackNotSet is returned when the tracing stack spec is unset
	ErrTracingStackNotSet = errors.New("tracingStack is not set")
)

// tempoComponents - TempoStack template components that accept a nodeSelector
var tempoComponents = []string{
	"distributor",
	"ingester",
	"compactor",
	"querier",
	"queryFrontend",
}

func validateTracingStorageSpec(spec telemetryv1.TracingObjectStorageSpec) error {
	if spec.Secret.Name == "" {
		return ErrTracingSecretNameRequired
	}
	if spec.Secret.Type == "" {
		return ErrTracingSecretTypeRequired
	}
	if !slices.Contains([]string{"s3", "azure", "gcs"}, spec.Secret.Type) {
		return ErrTracingInvalidSecretType
	}
	if spec.TLS != nil && spec.TLS.CA == "" {
		return ErrTracingCANameRequired
	}
	return nil
}

// TempoDistributorServiceName - name of the Service the Tempo Operator creates for the distributor
func TempoDistributorServiceName(instance *telemetryv1.MetricStorage) string {
	return fmt.Sprintf("tempo-%s-distributor", instance.Name)
}

// NewTempoStack - returns an empty TempoStack object with GVK, name and namespace set
func NewTempoStack(instance *telemetryv1.MetricStorage) *unstructured.Unstructured {
	u := &unstructured.Unstructured{}
	u.SetGroupVersionKind(TempoStackGVK)
	u.SetName(instance.Name)
	u.SetNamespace(instance.Namespace)
	return u
}

// TempoStackSpec - builds the TempoStack spec for the given MetricStorage instance
func TempoStackSpec(instance *telemetryv1.MetricStorage) (map[string]any, error) {
	ts := instance.Spec.TracingStack
	if ts == nil {
		return nil, ErrTracingStackNotSet
	}
	if err := validateTracingStorageSpec(ts.Storage); err != nil {
		return nil, err
	}

	secret := map[string]any{
		"name": ts.Storage.Secret.Name,
		"type": ts.Storage.Secret.Type,
	}
	if ts.Storage.Secret.CredentialMode != "" {
		secret["credentialMode"] = ts.Storage.Secret.CredentialMode
	}
	storage := map[string]any{
		"secret": secret,
	}
	if ts.Storage.TLS != nil {
		storage["tls"] = map[string]any{
			"enabled": true,
			"caName":  ts.Storage.TLS.CA,
		}
	}

	template := map[string]any{
		"queryFrontend": map[string]any{
			"jaegerQuery": map[string]any{
				"enabled": ts.JaegerQueryEnabled,
			},
		},
	}
	if ts.NodeSelector != nil && len(*ts.NodeSelector) > 0 {
		nodeSelector := map[string]any{}
		for k, v := range *ts.NodeSelector {
			nodeSelector[k] = v
		}
		for _, component := range tempoComponents {
			c, ok := template[component].(map[string]any)
			if !ok {
				c = map[string]any{}
			}
			c["nodeSelector"] = nodeSelector
			template[component] = c
		}
	}

	spec := map[string]any{
		"storage":  storage,
		"template": template,
		"retention": map[string]any{
			"global": map[string]any{
				"traces": ts.Retention.Duration.String(),
			},
		},
	}
	if !ts.StorageSize.IsZero() {
		spec["storageSize"] = ts.StorageSize.String()
	}
	if ts.StorageClassName != "" {
		spec["storageClassName"] = ts.StorageClassName
	}
	// TODO: multitenancy (gateway + openshift tenant mode) is not configured yet,
	// so the TempoStack runs in single-tenant mode.

	return spec, nil
}

// MergeTempoStackSpec - deep merges the desired spec into the existing TempoStack
// spec, so fields defaulted by the Tempo Operator are preserved and only the
// fields managed by telemetry-operator are overwritten.
func MergeTempoStackSpec(u *unstructured.Unstructured, desired map[string]any) {
	existing, ok := u.Object["spec"].(map[string]any)
	if !ok {
		existing = map[string]any{}
	}
	u.Object["spec"] = mergeMaps(existing, desired)
}

func mergeMaps(dst, src map[string]any) map[string]any {
	for k, v := range src {
		srcMap, srcIsMap := v.(map[string]any)
		dstMap, dstIsMap := dst[k].(map[string]any)
		if srcIsMap && dstIsMap {
			dst[k] = mergeMaps(dstMap, srcMap)
		} else {
			dst[k] = v
		}
	}
	return dst
}

// IsTempoStackReady - returns whether the TempoStack reports a Ready=True
// condition, plus the message of that condition (if any)
func IsTempoStackReady(u *unstructured.Unstructured) (bool, string) {
	conditions, found, err := unstructured.NestedSlice(u.Object, "status", "conditions")
	if err != nil || !found {
		return false, ""
	}
	for _, c := range conditions {
		cond, ok := c.(map[string]any)
		if !ok {
			continue
		}
		if cond["type"] == "Ready" {
			msg, _ := cond["message"].(string)
			return cond["status"] == "True", msg
		}
	}
	return false, ""
}
