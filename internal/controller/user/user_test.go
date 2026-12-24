/*
Copyright 2025 The Crossplane Authors.
*/

package user

import (
	"context"
	"testing"

	xpv1 "github.com/crossplane/crossplane/apis/v2/core/v2"
	"github.com/rossigee/provider-matrix/apis/user/v1beta1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
)

func TestGenerateUserSpecPasswordSecretRef(t *testing.T) {
	secret := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{Name: "user-pass", Namespace: "app"},
		Data:       map[string][]byte{"password": []byte("s3cret")},
	}
	kube := fake.NewClientBuilder().WithObjects(secret).Build()

	cr := &v1beta1.User{}
	cr.SetNamespace("app")
	cr.Spec.ForProvider.PasswordSecretRef = &xpv1.SecretKeySelector{
		SecretReference: xpv1.SecretReference{Name: "user-pass"},
		Key:             "password",
	}

	spec, err := generateUserSpec(context.Background(), kube, cr)
	if err != nil {
		t.Fatalf("generateUserSpec() unexpected error: %v", err)
	}
	if spec.Password != "s3cret" {
		t.Errorf("Password = %q, want s3cret", spec.Password)
	}
}

func TestGenerateUserSpecPasswordSecretRefMissingSecret(t *testing.T) {
	kube := fake.NewClientBuilder().Build()
	cr := &v1beta1.User{}
	cr.SetNamespace("app")
	cr.Spec.ForProvider.PasswordSecretRef = &xpv1.SecretKeySelector{
		SecretReference: xpv1.SecretReference{Name: "missing"},
		Key:             "password",
	}

	_, err := generateUserSpec(context.Background(), kube, cr)
	if err == nil {
		t.Fatal("generateUserSpec() error = nil, want missing secret")
	}
}

func TestGenerateUserSpecPasswordSecretRefMissingKey(t *testing.T) {
	secret := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{Name: "user-pass", Namespace: "app"},
		Data:       map[string][]byte{"other": []byte("nope")},
	}
	kube := fake.NewClientBuilder().WithObjects(secret).Build()
	cr := &v1beta1.User{}
	cr.SetNamespace("app")
	cr.Spec.ForProvider.PasswordSecretRef = &xpv1.SecretKeySelector{
		SecretReference: xpv1.SecretReference{Name: "user-pass"},
		Key:             "password",
	}

	_, err := generateUserSpec(context.Background(), kube, cr)
	if err == nil {
		t.Fatal("generateUserSpec() error = nil, want missing key")
	}
}
