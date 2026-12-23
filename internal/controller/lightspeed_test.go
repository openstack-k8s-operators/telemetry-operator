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

package controller

import (
	"testing"

	"github.com/onsi/gomega"
	corev1 "k8s.io/api/core/v1"
)

// TestHasServicePort checks the OpenStack Lightspeed dashboard is only
// enabled when one of the Lightspeed metrics services exposes the metrics
// port.
func TestHasServicePort(t *testing.T) {
	service := func(portNames ...string) corev1.Service {
		svc := corev1.Service{}
		for _, name := range portNames {
			svc.Spec.Ports = append(svc.Spec.Ports, corev1.ServicePort{Name: name})
		}
		return svc
	}
	for _, tc := range []struct {
		name     string
		services []corev1.Service
		want     bool
	}{
		{
			name:     "no services",
			services: nil,
			want:     false,
		},
		{
			name:     "service without ports",
			services: []corev1.Service{service()},
			want:     false,
		},
		{
			name:     "other port names only",
			services: []corev1.Service{service("http", "metrics")},
			want:     false,
		},
		{
			name:     "metrics port among others",
			services: []corev1.Service{service("http", openStackLightspeedMetricsPortName)},
			want:     true,
		},
		{
			name:     "metrics port on a later service",
			services: []corev1.Service{service("http"), service(openStackLightspeedMetricsPortName)},
			want:     true,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g := gomega.NewWithT(t)
			g.Expect(hasServicePort(tc.services, openStackLightspeedMetricsPortName)).To(gomega.Equal(tc.want))
		})
	}
}
