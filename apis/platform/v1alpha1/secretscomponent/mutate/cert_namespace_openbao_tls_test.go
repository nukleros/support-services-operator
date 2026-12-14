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

const testOpenbaoNamespace = "openbao-ns"

// fakeReconciler serves Get from a fake client.  Any other reconciler method panics,
// because the embedded interface is nil.
type fakeReconciler struct {
	workload.Reconciler

	client client.Client
}

func (r *fakeReconciler) Get(ctx context.Context, key client.ObjectKey, obj client.Object, opts ...client.GetOption) error {
	return r.client.Get(ctx, key, obj, opts...)
}

// issuerObject returns an unstructured cert-manager issuer of the given kind.
func issuerObject(kind, namespace, name string) *unstructured.Unstructured {
	u := &unstructured.Unstructured{}
	u.SetAPIVersion("cert-manager.io/v1")
	u.SetKind(kind)
	u.SetNamespace(namespace)
	u.SetName(name)

	return u
}

// serverCertificate returns a minimal openbao-tls Certificate whose issuerRef is
// rendered from the parent, as the generated create function does.
func serverCertificate(parent *platformv1alpha1.SecretsComponent) *unstructured.Unstructured {
	return &unstructured.Unstructured{
		Object: map[string]interface{}{
			"apiVersion": "cert-manager.io/v1",
			"kind":       "Certificate",
			"metadata": map[string]interface{}{
				"name":      "openbao-tls",
				"namespace": parent.Spec.Namespace,
			},
			"spec": map[string]interface{}{
				"issuerRef": map[string]interface{}{
					"name": parent.Spec.Openbao.Tls.IssuerRef.Name,
					"kind": parent.Spec.Openbao.Tls.IssuerRef.Kind,
				},
			},
		},
	}
}

func TestMutateCertNamespaceOpenbaoTlsIssuerRef(t *testing.T) {
	forbidden := apierrors.NewForbidden(schema.GroupResource{Group: "cert-manager.io", Resource: "issuers"}, "corp-ca", errors.New("denied"))

	cases := []struct {
		name          string
		issuerType    string
		issuerName    string
		issuerKind    string
		withReconcile bool
		existing      []client.Object
		getErr        error
		wantErr       string
		wantName      string
		wantKind      string
	}{
		{
			name:       "managed overrides name and kind without a reconciler",
			issuerType: "managed", issuerName: "corp-ca", issuerKind: "ClusterIssuer",
			wantName: "openbao-ca", wantKind: "Issuer",
		},
		{
			name:       "managed overrides name and kind with a reconciler and never looks up",
			issuerType: "managed", issuerName: "corp-ca", issuerKind: "ClusterIssuer",
			withReconcile: true, getErr: errors.New("unexpected lookup"),
			wantName: "openbao-ca", wantKind: "Issuer",
		},
		{
			name:       "unmanaged keeps name and kind without a reconciler",
			issuerType: "unmanaged", issuerName: "corp-ca", issuerKind: "ClusterIssuer",
			wantName: "corp-ca", wantKind: "ClusterIssuer",
		},
		{
			name:       "unmanaged Issuer in the openbao namespace",
			issuerType: "unmanaged", issuerName: "corp-ca", issuerKind: "Issuer",
			withReconcile: true,
			existing:      []client.Object{issuerObject("Issuer", testOpenbaoNamespace, "corp-ca")},
			wantName:      "corp-ca", wantKind: "Issuer",
		},
		{
			name:       "unmanaged Issuer only in another namespace",
			issuerType: "unmanaged", issuerName: "corp-ca", issuerKind: "Issuer",
			withReconcile: true,
			existing:      []client.Object{issuerObject("Issuer", "other-ns", "corp-ca")},
			wantErr:       "was not found",
		},
		{
			name:       "unmanaged Issuer missing",
			issuerType: "unmanaged", issuerName: "corp-ca", issuerKind: "Issuer",
			withReconcile: true,
			wantErr:       "was not found",
		},
		{
			name:       "unmanaged ClusterIssuer exists",
			issuerType: "unmanaged", issuerName: "corp-ca", issuerKind: "ClusterIssuer",
			withReconcile: true,
			existing:      []client.Object{issuerObject("ClusterIssuer", "", "corp-ca")},
			wantName:      "corp-ca", wantKind: "ClusterIssuer",
		},
		{
			name:       "unmanaged ClusterIssuer missing",
			issuerType: "unmanaged", issuerName: "corp-ca", issuerKind: "ClusterIssuer",
			withReconcile: true,
			wantErr:       "was not found",
		},
		{
			name:       "unmanaged lookup error",
			issuerType: "unmanaged", issuerName: "corp-ca", issuerKind: "Issuer",
			withReconcile: true, getErr: forbidden,
			wantErr: "unable to look up",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			parent := &platformv1alpha1.SecretsComponent{}
			parent.Spec.Namespace = testOpenbaoNamespace
			parent.Spec.Openbao.Tls.IssuerRef.Type = tc.issuerType
			parent.Spec.Openbao.Tls.IssuerRef.Name = tc.issuerName
			parent.Spec.Openbao.Tls.IssuerRef.Kind = tc.issuerKind

			var reconciler workload.Reconciler

			var req *workload.Request

			if tc.withReconcile {
				builder := fake.NewClientBuilder().WithObjects(tc.existing...)
				if tc.getErr != nil {
					getErr := tc.getErr
					builder = builder.WithInterceptorFuncs(interceptor.Funcs{
						Get: func(context.Context, client.WithWatch, client.ObjectKey, client.Object, ...client.GetOption) error {
							return getErr
						},
					})
				}

				reconciler = &fakeReconciler{client: builder.Build()}
				req = &workload.Request{Context: context.Background()}
			}

			objs, err := MutateCertNamespaceOpenbaoTls(serverCertificate(parent), parent, nil, reconciler, req)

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

			name, _, _ := unstructured.NestedString(u.Object, "spec", "issuerRef", "name")
			kind, _, _ := unstructured.NestedString(u.Object, "spec", "issuerRef", "kind")

			if name != tc.wantName || kind != tc.wantKind {
				t.Errorf("expected issuerRef %s/%s, got %s/%s", tc.wantKind, tc.wantName, kind, name)
			}
		})
	}
}
