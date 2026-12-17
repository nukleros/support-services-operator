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

package mutate

import (
	"context"
	"errors"
	"strings"
	"testing"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"

	"github.com/nukleros/operator-builder-tools/pkg/controller/workload"

	platformv1alpha1 "github.com/nukleros/support-services-operator/apis/platform/v1alpha1"
)

// openbaoStatefulSet returns a minimal openbao StatefulSet with just enough of the
// vendored pod template for the tls mutation to apply.
func openbaoStatefulSet() *unstructured.Unstructured {
	return &unstructured.Unstructured{
		Object: map[string]any{
			"apiVersion": "apps/v1",
			"kind":       "StatefulSet",
			"metadata": map[string]any{
				"name":      "openbao",
				"namespace": testOpenbaoNamespace,
			},
			"spec": map[string]any{
				"template": map[string]any{
					"spec": map[string]any{
						"containers": []any{
							map[string]any{
								"name": "openbao",
								"args": []any{"bao server"},
								"env": []any{
									map[string]any{"name": "BAO_K8S_POD_NAME"},
									map[string]any{"name": "BAO_ADDR", "value": "http://127.0.0.1:8200"},
									map[string]any{"name": "BAO_API_ADDR"},
								},
								"readinessProbe": map[string]any{
									"exec": map[string]any{
										"command": []any{"/bin/sh", "-ec", "bao status -tls-skip-verify"},
									},
								},
							},
						},
					},
				},
			},
		},
	}
}

// tlsSecret returns an openbao-tls Secret in the openbao namespace with the given
// keys, as cert-manager writes it when the issuer of the given kind and name issues
// it.  An empty issuer name leaves out the issuer annotations.
func tlsSecret(issuerKind, issuerName string, data map[string]any) *unstructured.Unstructured {
	u := &unstructured.Unstructured{}
	u.SetAPIVersion("v1")
	u.SetKind("Secret")
	u.SetNamespace(testOpenbaoNamespace)
	u.SetName(openbaoTLSSecretName)

	if issuerName != "" {
		u.SetAnnotations(map[string]string{
			"cert-manager.io/issuer-name":  issuerName,
			"cert-manager.io/issuer-kind":  issuerKind,
			"cert-manager.io/issuer-group": "cert-manager.io",
		})
	}

	if err := unstructured.SetNestedField(u.Object, data, "data"); err != nil {
		panic(err)
	}

	return u
}

// tlsVolumeKeys returns the keys the openbao-tls volume projects, or nil when the
// volume is not mounted.
func tlsVolumeKeys(t *testing.T, u *unstructured.Unstructured) []string {
	t.Helper()

	volumes, _, _ := unstructured.NestedSlice(u.Object, "spec", "template", "spec", "volumes")

	for _, raw := range volumes {
		volume, _ := raw.(map[string]any)
		if volume["name"] != openbaoTLSVolumeName {
			continue
		}

		items, _, _ := unstructured.NestedSlice(volume, "secret", "items")

		keys := []string{}

		for _, item := range items {
			key, _, _ := unstructured.NestedString(item.(map[string]any), "key")
			keys = append(keys, key)
		}

		return keys
	}

	return nil
}

func TestMutateStatefulSetNamespaceOpenbaoTlsCA(t *testing.T) {
	const (
		tlsCrt = "dGxzLmNydA==" // base64 of tls.crt
		tlsKey = "dGxzLmtleQ==" // base64 of tls.key
		caCrt  = "Y2EuY3J0"     // base64 of ca.crt
	)

	forbidden := apierrors.NewForbidden(schema.GroupResource{Resource: "secrets"}, openbaoTLSSecretName, errors.New("denied"))
	unexpected := errors.New("unexpected lookup")

	cases := []struct {
		name       string
		tlsEnabled bool
		issuerType string
		existing   []client.Object
		getErr     error
		wantErr    string
		wantKeys   []string
	}{
		{
			name:       "tls disabled never looks up the secret",
			tlsEnabled: false, issuerType: "unmanaged",
			getErr: unexpected,
		},
		{
			name:       "managed never looks up the secret and still requires ca.crt in the volume",
			tlsEnabled: true, issuerType: "managed",
			getErr:   unexpected,
			wantKeys: []string{"tls.crt", "tls.key", "ca.crt"},
		},
		{
			name:       "unmanaged secret not issued yet",
			tlsEnabled: true, issuerType: "unmanaged",
			wantKeys: []string{"tls.crt", "tls.key", "ca.crt"},
		},
		{
			name:       "unmanaged secret with ca.crt",
			tlsEnabled: true, issuerType: "unmanaged",
			existing: []client.Object{tlsSecret("ClusterIssuer", "corp-acme", map[string]any{"tls.crt": tlsCrt, "tls.key": tlsKey, "ca.crt": caCrt})},
			wantKeys: []string{"tls.crt", "tls.key", "ca.crt"},
		},
		{
			name:       "unmanaged secret without ca.crt",
			tlsEnabled: true, issuerType: "unmanaged",
			existing: []client.Object{tlsSecret("ClusterIssuer", "corp-acme", map[string]any{"tls.crt": tlsCrt, "tls.key": tlsKey})},
			wantErr:  "has no ca.crt key: the unmanaged ClusterIssuer corp-acme",
		},
		{
			name:       "unmanaged secret with an empty ca.crt",
			tlsEnabled: true, issuerType: "unmanaged",
			existing: []client.Object{tlsSecret("ClusterIssuer", "corp-acme", map[string]any{"tls.crt": tlsCrt, "tls.key": tlsKey, "ca.crt": ""})},
			wantErr:  "has no ca.crt key",
		},
		{
			name:       "unmanaged secret without ca.crt from a previous issuer",
			tlsEnabled: true, issuerType: "unmanaged",
			existing: []client.Object{tlsSecret("ClusterIssuer", "old-acme", map[string]any{"tls.crt": tlsCrt, "tls.key": tlsKey})},
			wantKeys: []string{"tls.crt", "tls.key", "ca.crt"},
		},
		{
			name:       "unmanaged secret without ca.crt from an Issuer of the same name",
			tlsEnabled: true, issuerType: "unmanaged",
			existing: []client.Object{tlsSecret("Issuer", "corp-acme", map[string]any{"tls.crt": tlsCrt, "tls.key": tlsKey})},
			wantKeys: []string{"tls.crt", "tls.key", "ca.crt"},
		},
		{
			name:       "unmanaged secret without ca.crt or issuer annotations",
			tlsEnabled: true, issuerType: "unmanaged",
			existing: []client.Object{tlsSecret("", "", map[string]any{"tls.crt": tlsCrt, "tls.key": tlsKey})},
			wantKeys: []string{"tls.crt", "tls.key", "ca.crt"},
		},
		{
			name:       "unmanaged lookup error",
			tlsEnabled: true, issuerType: "unmanaged",
			getErr:  forbidden,
			wantErr: "unable to look up Secret",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			parent := &platformv1alpha1.SecretsComponent{}
			parent.Spec.Namespace = testOpenbaoNamespace
			parent.Spec.Openbao.Tls.Enabled = tc.tlsEnabled
			parent.Spec.Openbao.Tls.IssuerRef.Type = tc.issuerType
			parent.Spec.Openbao.Tls.IssuerRef.Name = "corp-acme"
			parent.Spec.Openbao.Tls.IssuerRef.Kind = "ClusterIssuer"

			builder := fake.NewClientBuilder().WithObjects(tc.existing...)
			if tc.getErr != nil {
				getErr := tc.getErr
				builder = builder.WithInterceptorFuncs(interceptor.Funcs{
					Get: func(context.Context, client.WithWatch, client.ObjectKey, client.Object, ...client.GetOption) error {
						return getErr
					},
				})
			}

			reconciler := &fakeReconciler{client: builder.Build()}
			req := &workload.Request{Context: context.Background()}

			objs, err := MutateStatefulSetNamespaceOpenbao(openbaoStatefulSet(), parent, nil, reconciler, req)

			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("expected error containing %q, got %v", tc.wantErr, err)
				}

				return
			}

			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}

			if len(objs) != 1 {
				t.Fatalf("expected 1 object, got %d", len(objs))
			}

			u, ok := objs[0].(*unstructured.Unstructured)
			if !ok {
				t.Fatalf("expected *unstructured.Unstructured, got %T", objs[0])
			}

			if got := tlsVolumeKeys(t, u); strings.Join(got, ",") != strings.Join(tc.wantKeys, ",") {
				t.Errorf("expected openbao-tls volume keys %v, got %v", tc.wantKeys, got)
			}
		})
	}
}
